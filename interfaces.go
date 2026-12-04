// Copyright 2026 Christopher Chow. See LICENSE and README.md.

package main

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"reflect"
	"strings"
	"syscall"
)

type interfaceState struct {
	Name      string     `json:"name"`
	Present   bool       `json:"present"`
	Index     int        `json:"if_index"`
	Flags     net.Flags  `json:"-"`
	OperState string     `json:"oper_state"`
	IPv4      netip.Addr `json:"ipv4,omitempty"`
	Prefix    int        `json:"prefix_length,omitempty"`
	Broadcast netip.Addr `json:"broadcast,omitempty"`
	Ready     bool       `json:"ready"`
}

func readInterfaceState(name string) interfaceState {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return interfaceState{Name: name}
	}
	addresses, _ := iface.Addrs()
	return interfaceStateFrom(name, *iface, addresses, readOperState(name))
}

func interfaceStateFrom(name string, iface net.Interface, addresses []net.Addr, operState string) interfaceState {
	state := interfaceState{
		Name: name, Present: true, Index: iface.Index, Flags: iface.Flags, OperState: operState,
	}
	for _, address := range addresses {
		ipNet, ok := address.(*net.IPNet)
		if !ok {
			continue
		}
		ip := ipNet.IP.To4()
		mask := ipNet.Mask
		if ip == nil || len(mask) != net.IPv4len {
			continue
		}
		prefix, bits := mask.Size()
		if bits != 32 {
			continue
		}
		state.IPv4, _ = netip.AddrFromSlice(ip)
		state.Prefix = prefix
		if iface.Flags&net.FlagBroadcast != 0 {
			var broadcast [4]byte
			for index := range broadcast {
				broadcast[index] = ip[index] | ^mask[index]
			}
			state.Broadcast = netip.AddrFrom4(broadcast)
		}
		break
	}

	state.Ready = state.Index > 0 && state.Flags&net.FlagUp != 0 &&
		operState != "down" && operState != "lowerlayerdown" &&
		operState != "notpresent" && state.IPv4.IsValid()
	return state
}

func readOperState(name string) string {
	data, err := os.ReadFile("/sys/class/net/" + name + "/operstate")
	return normalizeOperState(data, err)
}

func normalizeOperState(data []byte, err error) string {
	if err != nil {
		return "unknown"
	}
	return strings.ToLower(strings.TrimSpace(string(data)))
}

func readInterfaceStates(names []string) ([]interfaceState, bool) {
	return collectInterfaceStates(names, readInterfaceState)
}

func collectInterfaceStates(names []string, readState func(string) interfaceState) ([]interfaceState, bool) {
	states := make([]interfaceState, 0, len(names))
	ready := len(names) > 0
	for _, name := range names {
		state := readState(name)
		states = append(states, state)
		ready = ready && state.Ready
	}
	return states, ready
}

type sender struct {
	iface interfaceState
	fd    int
}

func openSender(iface interfaceState) (sender, error) {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_RAW, syscall.IPPROTO_RAW)
	if err != nil {
		return sender{}, err
	}
	closeOnError := func(err error) (sender, error) {
		_ = syscall.Close(fd)
		return sender{}, err
	}
	if err := syscall.SetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1); err != nil {
		return closeOnError(err)
	}
	if err := syscall.SetsockoptInt(fd, syscall.IPPROTO_IP, ipHeaderIncluded, 1); err != nil {
		return closeOnError(err)
	}
	if err := syscall.SetsockoptString(fd, syscall.SOL_SOCKET, soBindToDevice, iface.Name); err != nil {
		return closeOnError(err)
	}
	return sender{iface: iface, fd: fd}, nil
}

func openSenders(states []interfaceState) ([]sender, error) {
	senders := make([]sender, 0, len(states))
	for _, state := range states {
		opened, err := openSender(state)
		if err != nil {
			closeSenders(senders)
			return nil, fmt.Errorf("open raw socket for %s: %w", state.Name, err)
		}
		senders = append(senders, opened)
	}
	return senders, nil
}

func closeSenders(senders []sender) {
	for _, opened := range senders {
		_ = syscall.Close(opened.fd)
	}
}

func openReceiver(cfg config, states []interfaceState) (int, error) {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, syscall.IPPROTO_UDP)
	if err != nil {
		return -1, err
	}
	closeOnError := func(err error) (int, error) {
		_ = syscall.Close(fd)
		return -1, err
	}
	for _, option := range []struct{ level, name, value int }{
		{syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1},
		{syscall.SOL_SOCKET, soReusePort, 1},
		{syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1},
		{syscall.IPPROTO_IP, ipReceiveTTL, 1},
		{syscall.IPPROTO_IP, ipPacketInfo, 1},
	} {
		if err := syscall.SetsockoptInt(fd, option.level, option.name, option.value); err != nil {
			return closeOnError(err)
		}
	}
	timeout := syscall.NsecToTimeval(defaultPollInterval.Nanoseconds())
	if err := syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &timeout); err != nil {
		return closeOnError(err)
	}
	if err := syscall.Bind(fd, &syscall.SockaddrInet4{Port: cfg.port}); err != nil {
		return closeOnError(err)
	}
	for _, group := range cfg.multicast {
		groupBytes := group.As4()
		for _, iface := range states {
			if !iface.Ready || !iface.IPv4.IsValid() {
				continue
			}
			request := &syscall.IPMreq{Multiaddr: groupBytes, Interface: iface.IPv4.As4()}
			if err := syscall.SetsockoptIPMreq(fd, syscall.IPPROTO_IP, syscall.IP_ADD_MEMBERSHIP, request); err != nil {
				return closeOnError(fmt.Errorf("join %s on %s: %w", group, iface.Name, err))
			}
		}
	}
	return fd, nil
}

func managedInterface(states []interfaceState, index int) (interfaceState, bool) {
	for _, state := range states {
		if state.Ready && state.Index == index {
			return state, true
		}
	}
	return interfaceState{}, false
}

func shouldRefreshInterfaces(previous, current []interfaceState, previousReady, ready, applied bool) bool {
	return !applied || previousReady != ready || !reflect.DeepEqual(previous, current)
}
