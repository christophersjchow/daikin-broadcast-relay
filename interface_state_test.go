package main

import (
	"net"
	"net/netip"
	"testing"
)

func TestShouldRefreshInterfacesWhenNetworkStateChanges(t *testing.T) {
	previous := []interfaceState{{
		Name:      "eth0.30",
		Present:   true,
		Index:     4,
		Flags:     net.FlagUp | net.FlagBroadcast,
		OperState: "up",
		IPv4:      netip.MustParseAddr("192.168.30.2"),
		Prefix:    24,
		Broadcast: netip.MustParseAddr("192.168.30.255"),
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
			Name: "eth0.30", Present: true, Index: 12,
			Flags: net.FlagUp | net.FlagBroadcast, OperState: "up",
			IPv4: netip.MustParseAddr("192.168.30.2"), Prefix: 24,
			Broadcast: netip.MustParseAddr("192.168.30.255"), Ready: true,
		}}, currentReady: true, applied: true, want: true},
		{name: "link no longer ready", current: []interfaceState{{Name: "eth0.30", Present: true, Index: 4}}, currentReady: false, applied: true, want: true},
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
		{Name: "eth0.30", Index: 4, Ready: true},
		{Name: "eth0.40", Index: 5, Ready: false},
	}

	got, found := managedInterface(states, 4)
	if !found || got.Name != "eth0.30" {
		t.Fatalf("managedInterface() = (%#v, %t), want eth0.30 and true", got, found)
	}
	if _, found := managedInterface(states, 5); found {
		t.Fatal("managedInterface() found an interface that is not ready")
	}
}
