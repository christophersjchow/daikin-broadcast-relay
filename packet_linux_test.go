//go:build linux

package main

import (
	"net"
	"net/netip"
	"syscall"
	"testing"
	"time"
)

func TestReadPacketDecodesIPv4AncillaryMetadata(t *testing.T) {
	receiver := newTestUDPReceiver(t, true)
	sendTestDatagram(t, receiver.addr.Port, []byte("relay discovery"))

	got, err := readPacket(receiver.fd)
	if err != nil {
		t.Fatalf("readPacket() error = %v", err)
	}
	if got.source != netip.MustParseAddr("127.0.0.1") {
		t.Errorf("source = %s, want 127.0.0.1", got.source)
	}
	if got.sourcePort <= 0 {
		t.Errorf("source port = %d, want an ephemeral port", got.sourcePort)
	}
	if got.destination != netip.MustParseAddr("127.0.0.1") {
		t.Errorf("destination = %s, want 127.0.0.1", got.destination)
	}
	if got.interfaceID <= 0 {
		t.Errorf("interface ID = %d, want a positive index", got.interfaceID)
	}
	if got.ttl <= 0 {
		t.Errorf("TTL = %d, want a positive value", got.ttl)
	}
	if string(got.payload) != "relay discovery" {
		t.Errorf("payload = %q, want %q", got.payload, "relay discovery")
	}
}

func TestReadPacketRejectsMissingAncillaryMetadata(t *testing.T) {
	receiver := newTestUDPReceiver(t, false)
	sendTestDatagram(t, receiver.addr.Port, []byte("without metadata"))

	if _, err := readPacket(receiver.fd); err != errInvalidPacket {
		t.Fatalf("readPacket() error = %v, want %v", err, errInvalidPacket)
	}
}

func TestOpenReceiverBindsSocket(t *testing.T) {
	fd, err := openReceiver(config{}, nil)
	if err != nil {
		t.Fatalf("openReceiver() error = %v", err)
	}
	t.Cleanup(func() { _ = syscall.Close(fd) })
	address, err := syscall.Getsockname(fd)
	if err != nil {
		t.Fatalf("getsockname() error = %v", err)
	}
	bound, ok := address.(*syscall.SockaddrInet4)
	if !ok || bound.Port == 0 {
		t.Errorf("bound address = %#v, want an IPv4 socket on an ephemeral port", address)
	}
}

func TestOpenReceiverJoinsConfiguredMulticastGroup(t *testing.T) {
	state := interfaceState{
		Name: "lo", Present: true, Index: 1, Flags: net.FlagUp, OperState: "up",
		IPv4: netip.MustParseAddr("127.0.0.1"), Prefix: 8,
		Broadcast: netip.MustParseAddr("127.255.255.255"), Ready: true,
	}
	fd, err := openReceiver(config{multicast: []netip.Addr{netip.MustParseAddr("239.255.255.250")}}, []interfaceState{state})
	if err != nil {
		t.Skipf("kernel does not allow joining multicast on loopback: %v", err)
	}
	t.Cleanup(func() { _ = syscall.Close(fd) })
}

func TestOpenReceiverReturnsBindError(t *testing.T) {
	if _, err := openReceiver(config{port: 65536}, nil); err == nil {
		t.Fatal("openReceiver() succeeded with an invalid port")
	}
}

type testUDPReceiver struct {
	fd   int
	addr syscall.SockaddrInet4
}

func newTestUDPReceiver(t *testing.T, ancillary bool) testUDPReceiver {
	t.Helper()
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, syscall.IPPROTO_UDP)
	if err != nil {
		t.Fatalf("create UDP receiver: %v", err)
	}
	t.Cleanup(func() { _ = syscall.Close(fd) })
	if ancillary {
		for _, option := range []struct{ name, value int }{{ipPacketInfo, 1}, {ipReceiveTTL, 1}} {
			if err := syscall.SetsockoptInt(fd, syscall.IPPROTO_IP, option.name, option.value); err != nil {
				t.Fatalf("enable socket option %d: %v", option.name, err)
			}
		}
	}
	timeout := syscall.NsecToTimeval(2 * time.Second.Nanoseconds())
	if err := syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &timeout); err != nil {
		t.Fatalf("set receive timeout: %v", err)
	}
	if err := syscall.Bind(fd, &syscall.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err != nil {
		t.Fatalf("bind UDP receiver: %v", err)
	}
	address, err := syscall.Getsockname(fd)
	if err != nil {
		t.Fatalf("get UDP receiver address: %v", err)
	}
	bound, ok := address.(*syscall.SockaddrInet4)
	if !ok {
		t.Fatalf("bound address = %T, want SockaddrInet4", address)
	}
	return testUDPReceiver{fd: fd, addr: *bound}
}

func sendTestDatagram(t *testing.T, port int, payload []byte) {
	t.Helper()
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, syscall.IPPROTO_UDP)
	if err != nil {
		t.Fatalf("create UDP sender: %v", err)
	}
	t.Cleanup(func() { _ = syscall.Close(fd) })
	if err := syscall.Sendto(fd, payload, 0, &syscall.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}, Port: port}); err != nil {
		t.Fatalf("send UDP datagram: %v", err)
	}
}
