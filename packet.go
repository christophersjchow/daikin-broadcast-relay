// Copyright 2026 Christopher Chow. See LICENSE and README.md.

package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"syscall"
)

type receivedPacket struct {
	source      netip.Addr
	sourcePort  int
	destination netip.Addr
	interfaceID int
	ttl         int
	payload     []byte
}

var errInvalidPacket = errors.New("missing or invalid IPv4 packet metadata")

func readPacket(fd int) (receivedPacket, error) {
	buffer := make([]byte, maxUDPPayload)
	oob := make([]byte, syscall.CmsgSpace(12)+syscall.CmsgSpace(4))
	length, oobLength, flags, address, err := syscall.Recvmsg(fd, buffer, oob, 0)
	if err != nil {
		return receivedPacket{}, err
	}
	if flags&(syscall.MSG_TRUNC|syscall.MSG_CTRUNC) != 0 {
		return receivedPacket{}, errInvalidPacket
	}
	source, ok := address.(*syscall.SockaddrInet4)
	if !ok {
		return receivedPacket{}, errInvalidPacket
	}
	packet := receivedPacket{
		source:     netip.AddrFrom4(source.Addr),
		sourcePort: source.Port,
		payload:    append([]byte(nil), buffer[:length]...),
	}
	messages, err := syscall.ParseSocketControlMessage(oob[:oobLength])
	if err != nil {
		return receivedPacket{}, errInvalidPacket
	}
	for _, message := range messages {
		if message.Header.Level != syscall.IPPROTO_IP {
			continue
		}
		switch message.Header.Type {
		case ipPacketInfo:
			if len(message.Data) >= 12 {
				packet.interfaceID = int(int32(binary.NativeEndian.Uint32(message.Data[:4])))
				packet.destination = netip.AddrFrom4([4]byte{
					message.Data[8], message.Data[9], message.Data[10], message.Data[11],
				})
			}
		case ipTTLMessage:
			if len(message.Data) >= 4 {
				packet.ttl = int(int32(binary.NativeEndian.Uint32(message.Data[:4])))
			}
		}
	}
	if packet.interfaceID <= 0 || packet.ttl <= 0 || !packet.destination.IsValid() {
		return receivedPacket{}, errInvalidPacket
	}
	return packet, nil
}

func isReceiveTimeout(err error) bool {
	return errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EINTR)
}

func makeIPv4UDP(source, destination netip.Addr, sourcePort, destinationPort, ttl int, payload []byte) ([]byte, error) {
	if !source.Is4() || !destination.Is4() {
		return nil, fmt.Errorf("relay addresses must be IPv4")
	}
	if ttl < 1 || ttl > 255 {
		return nil, fmt.Errorf("IPv4 TTL must be between 1 and 255")
	}
	if len(payload) > maxUDPPayload || sourcePort < 1 || sourcePort > 65535 || destinationPort < 1 || destinationPort > 65535 {
		return nil, fmt.Errorf("invalid UDP packet size or port")
	}
	packet := make([]byte, ipHeaderLength+udpHeaderLength+len(payload))
	packet[0] = 0x45
	binary.BigEndian.PutUint16(packet[2:4], uint16(len(packet)))
	binary.BigEndian.PutUint16(packet[4:6], 0x1234)
	packet[8] = byte(ttl)
	packet[9] = byte(syscall.IPPROTO_UDP)
	copy(packet[12:16], source.AsSlice())
	copy(packet[16:20], destination.AsSlice())
	binary.BigEndian.PutUint16(packet[10:12], ipv4Checksum(packet[:ipHeaderLength]))

	udp := packet[ipHeaderLength:]
	binary.BigEndian.PutUint16(udp[0:2], uint16(sourcePort))
	binary.BigEndian.PutUint16(udp[2:4], uint16(destinationPort))
	binary.BigEndian.PutUint16(udp[4:6], uint16(udpHeaderLength+len(payload)))
	copy(udp[udpHeaderLength:], payload)
	return packet, nil
}

func ipv4Checksum(header []byte) uint16 {
	var sum uint32
	for index := 0; index+1 < len(header); index += 2 {
		sum += uint32(binary.BigEndian.Uint16(header[index : index+2]))
	}
	for sum>>16 != 0 {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

func isRelayEcho(packet receivedPacket, relayID int) bool {
	return packet.ttl == relayID+ttlIDOffset
}

type outboundPacket struct {
	source      netip.Addr
	sourcePort  int
	destination netip.Addr
	datagram    []byte
}

func sendPacket(fd int, datagram []byte, destination netip.Addr) error {
	return syscall.Sendto(fd, datagram, 0, &syscall.SockaddrInet4{Addr: destination.As4()})
}

func buildForwardedPacket(cfg config, packet receivedPacket, from, output interfaceState) (outboundPacket, error) {
	source := packet.source
	sourcePort := packet.sourcePort
	switch cfg.spoofSource {
	case spoofLocalPort:
		source = output.IPv4
		sourcePort = cfg.port
	case spoofLocalSrc:
		source = output.IPv4
	default:
		if cfg.spoofSource.IsValid() {
			source = cfg.spoofSource
		}
	}

	destination := packet.destination
	if cfg.targetOverride.IsValid() {
		destination = cfg.targetOverride
		if destination == globalBroadcast && output.Broadcast.IsValid() {
			destination = output.Broadcast
		}
	} else if packet.destination == globalBroadcast || packet.destination == from.Broadcast {
		if output.Broadcast.IsValid() {
			destination = output.Broadcast
		}
	}

	datagram, err := makeIPv4UDP(source, destination, sourcePort, cfg.port, cfg.relayID+ttlIDOffset, packet.payload)
	if err != nil {
		return outboundPacket{}, err
	}
	return outboundPacket{
		source: source, sourcePort: sourcePort, destination: destination, datagram: datagram,
	}, nil
}

func forward(logger *slog.Logger, cfg config, packet receivedPacket, states []interfaceState, senders []sender, sendPacket func(int, []byte, netip.Addr) error) {
	if isRelayEcho(packet, cfg.relayID) {
		logger.Debug("relay echo ignored", "source_ip", packet.source.String(), "source_port", packet.sourcePort)
		return
	}
	from, found := managedInterface(states, packet.interfaceID)
	if !found {
		logger.Debug("packet received on unmanaged interface", "interface_index", packet.interfaceID)
		return
	}
	for _, output := range senders {
		iface := output.iface
		if iface.Index == from.Index {
			continue
		}
		outbound, err := buildForwardedPacket(cfg, packet, from, iface)
		if err != nil {
			logger.Warn("dropping packet that could not be built", "egress_interface", iface.Name, "error", err.Error())
			return
		}
		err = sendPacket(output.fd, outbound.datagram, outbound.destination)
		if err != nil {
			logger.Error("failed to send packet", "egress_interface", iface.Name, "error", err.Error())
			continue
		}
		logger.Debug("packet relayed", "source_ip", outbound.source.String(), "source_port", outbound.sourcePort,
			"destination_ip", outbound.destination.String(), "destination_port", cfg.port, "egress_interface", iface.Name)
	}
}
