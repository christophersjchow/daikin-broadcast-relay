package main

import (
	"errors"
	"net"
	"net/netip"
	"reflect"
	"testing"
)

func TestShouldRefreshInterfacesWhenNetworkStateChanges(t *testing.T) {
	previous := []interfaceState{{
		Name:      "eth0.100",
		Present:   true,
		Index:     4,
		Flags:     net.FlagUp | net.FlagBroadcast,
		OperState: "up",
		IPv4:      netip.MustParseAddr("192.0.2.2"),
		Prefix:    24,
		Broadcast: netip.MustParseAddr("192.0.2.255"),
		Ready:     true,
	}}

	tests := []struct {
		name         string
		current      []interfaceState
		currentReady bool
		applied      bool
		want         bool
	}{
		{name: "unchanged", current: previous, currentReady: true, applied: true, want: false},
		{name: "new interface index", current: []interfaceState{{
			Name: "eth0.100", Present: true, Index: 12,
			Flags: net.FlagUp | net.FlagBroadcast, OperState: "up",
			IPv4: netip.MustParseAddr("192.0.2.2"), Prefix: 24,
			Broadcast: netip.MustParseAddr("192.0.2.255"), Ready: true,
		}}, currentReady: true, applied: true, want: true},
		{name: "link no longer ready", current: []interfaceState{{Name: "eth0.100", Present: true, Index: 4}}, currentReady: false, applied: true, want: true},
		{name: "sockets not yet applied", current: previous, currentReady: true, applied: false, want: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := shouldRefreshInterfaces(previous, test.current, true, test.currentReady, test.applied)
			if got != test.want {
				t.Errorf("shouldRefreshInterfaces() = %t, want %t", got, test.want)
			}
		})
	}
}

func TestManagedInterfaceUsesCurrentReadyIfindex(t *testing.T) {
	states := []interfaceState{
		{Name: "eth0", Index: 2, Ready: true},
		{Name: "eth0.100", Index: 4, Ready: true},
		{Name: "eth0.200", Index: 5, Ready: false},
	}

	got, found := managedInterface(states, 4)
	if !found || got.Name != "eth0.100" {
		t.Fatalf("managedInterface() = (%#v, %t), want eth0.100 and true", got, found)
	}
	if _, found := managedInterface(states, 5); found {
		t.Fatal("managedInterface() found an interface that is not ready")
	}
}

func TestInterfaceStateFromParsesAddressesAndReadiness(t *testing.T) {
	_, ipv4, err := net.ParseCIDR("192.0.2.25/24")
	if err != nil {
		t.Fatal(err)
	}
	ipv4.IP = net.ParseIP("192.0.2.25")
	_, ipv6, err := net.ParseCIDR("2001:db8::25/64")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name       string
		iface      net.Interface
		addresses  []net.Addr
		operState  string
		wantReady  bool
		wantIPv4   netip.Addr
		wantPrefix int
		wantBcast  netip.Addr
	}{
		{
			name: "ready broadcast interface", iface: net.Interface{Name: "eth0", Index: 2, Flags: net.FlagUp | net.FlagBroadcast},
			addresses: []net.Addr{ipv4}, operState: "up", wantReady: true,
			wantIPv4: netip.MustParseAddr("192.0.2.25"), wantPrefix: 24, wantBcast: netip.MustParseAddr("192.0.2.255"),
		},
		{
			name: "ready non-broadcast interface", iface: net.Interface{Name: "eth1", Index: 3, Flags: net.FlagUp},
			addresses: []net.Addr{ipv4}, operState: "unknown", wantReady: true,
			wantIPv4: netip.MustParseAddr("192.0.2.25"), wantPrefix: 24,
		},
		{
			name: "link down", iface: net.Interface{Index: 2, Flags: net.FlagBroadcast}, addresses: []net.Addr{ipv4}, operState: "up",
			wantIPv4: netip.MustParseAddr("192.0.2.25"), wantPrefix: 24, wantBcast: netip.MustParseAddr("192.0.2.255"),
		},
		{
			name: "operstate down", iface: net.Interface{Index: 2, Flags: net.FlagUp}, addresses: []net.Addr{ipv4}, operState: "down",
			wantIPv4: netip.MustParseAddr("192.0.2.25"), wantPrefix: 24,
		},
		{
			name: "lower layer down", iface: net.Interface{Index: 2, Flags: net.FlagUp}, addresses: []net.Addr{ipv4}, operState: "lowerlayerdown",
			wantIPv4: netip.MustParseAddr("192.0.2.25"), wantPrefix: 24,
		},
		{
			name: "not present operstate", iface: net.Interface{Index: 2, Flags: net.FlagUp}, addresses: []net.Addr{ipv4}, operState: "notpresent",
			wantIPv4: netip.MustParseAddr("192.0.2.25"), wantPrefix: 24,
		},
		{
			name: "missing index", iface: net.Interface{Flags: net.FlagUp}, addresses: []net.Addr{ipv4}, operState: "up",
			wantIPv4: netip.MustParseAddr("192.0.2.25"), wantPrefix: 24,
		},
		{name: "IPv6 only", iface: net.Interface{Index: 2, Flags: net.FlagUp}, addresses: []net.Addr{ipv6}, operState: "up"},
		{name: "nil addresses", iface: net.Interface{Index: 2, Flags: net.FlagUp}, operState: "up"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := interfaceStateFrom(test.iface.Name, test.iface, test.addresses, test.operState)
			if got.Ready != test.wantReady {
				t.Errorf("Ready = %t, want %t (state %#v)", got.Ready, test.wantReady, got)
			}
			if got.IPv4 != test.wantIPv4 || got.Prefix != test.wantPrefix {
				t.Errorf("IPv4/prefix = %s/%d, want %s/%d", got.IPv4, got.Prefix, test.wantIPv4, test.wantPrefix)
			}
			if got.Broadcast != test.wantBcast {
				t.Errorf("Broadcast = %s, want %s", got.Broadcast, test.wantBcast)
			}
		})
	}
}

func TestInterfaceStateFromSkipsUnsupportedAddressesAndMasks(t *testing.T) {
	_, ipv4, err := net.ParseCIDR("192.0.2.25/24")
	if err != nil {
		t.Fatal(err)
	}
	ipv4.IP = net.ParseIP("192.0.2.25")
	badMask := &net.IPNet{IP: net.ParseIP("192.0.2.25"), Mask: net.CIDRMask(24, 128)}
	got := interfaceStateFrom("eth0", net.Interface{Name: "eth0", Index: 2, Flags: net.FlagUp},
		[]net.Addr{&net.IPAddr{IP: net.ParseIP("192.0.2.30")}, badMask, ipv4}, "up")
	if got.IPv4 != netip.MustParseAddr("192.0.2.25") || got.Prefix != 24 {
		t.Fatalf("interfaceStateFrom() = %#v, want the valid IPv4 address after skipped entries", got)
	}
}

func TestNormalizeOperState(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		err  error
		want string
	}{
		{name: "normalizes", data: []byte(" UP\n"), want: "up"},
		{name: "empty state", data: []byte(" \n"), want: ""},
		{name: "read failure", err: errors.New("missing"), want: "unknown"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := normalizeOperState(test.data, test.err); got != test.want {
				t.Errorf("normalizeOperState() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestCollectInterfaceStatesAggregatesReadinessAndPreservesOrder(t *testing.T) {
	states := map[string]interfaceState{
		"eth0": {Name: "eth0", Ready: true},
		"eth1": {Name: "eth1", Ready: false},
	}
	var calls []string
	got, ready := collectInterfaceStates([]string{"eth0", "eth1"}, func(name string) interfaceState {
		calls = append(calls, name)
		return states[name]
	})
	if ready {
		t.Fatal("collectInterfaceStates() reported ready when one interface was not ready")
	}
	if !reflect.DeepEqual(calls, []string{"eth0", "eth1"}) {
		t.Errorf("read order = %v, want [eth0 eth1]", calls)
	}
	if !reflect.DeepEqual(got, []interfaceState{states["eth0"], states["eth1"]}) {
		t.Errorf("states = %#v, want configured order", got)
	}

	empty, emptyReady := collectInterfaceStates(nil, func(string) interfaceState { t.Fatal("unexpected state read"); return interfaceState{} })
	if len(empty) != 0 || emptyReady {
		t.Errorf("empty collection = (%#v, %t), want empty and not ready", empty, emptyReady)
	}
}

func TestReadInterfaceStateFindsLoopback(t *testing.T) {
	interfaces, err := net.Interfaces()
	if err != nil {
		t.Fatalf("net.Interfaces() error = %v", err)
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagLoopback == 0 {
			continue
		}
		got := readInterfaceState(iface.Name)
		if !got.Present || got.Index <= 0 || got.Name != iface.Name {
			t.Fatalf("readInterfaceState(%q) = %#v, want a present loopback interface", iface.Name, got)
		}
		return
	}
	t.Fatal("net.Interfaces() returned no loopback interface")
}

func TestReadInterfaceStateReportsMissingInterface(t *testing.T) {
	got := readInterfaceState("codex-interface-does-not-exist")
	if got.Present || got.Ready || got.Name != "codex-interface-does-not-exist" {
		t.Errorf("readInterfaceState() = %#v, want a missing interface state", got)
	}
}

func TestOpenSendersHandlesNoConfiguredInterfaces(t *testing.T) {
	got, err := openSenders(nil)
	if err != nil {
		t.Fatalf("openSenders(nil) error = %v", err)
	}
	if len(got) != 0 {
		t.Errorf("openSenders(nil) = %#v, want no senders", got)
	}
	closeSenders(got)
}
