package main

import (
	"bytes"
	"net/netip"
	"testing"
)

func TestBuildForwardedPacketAppliesRelayOverrides(t *testing.T) {
	from := interfaceState{
		Name:      "eth0",
		Index:     2,
		IPv4:      netip.MustParseAddr("192.168.10.2"),
		Broadcast: netip.MustParseAddr("192.168.10.255"),
		Ready:     true,
	}
	output := interfaceState{
		Name:      "eth0.30",
		Index:     4,
		IPv4:      netip.MustParseAddr("192.168.30.2"),
		Broadcast: netip.MustParseAddr("192.168.30.255"),
		Ready:     true,
	}
	packet := receivedPacket{
		source:      netip.MustParseAddr("192.168.10.50"),
		sourcePort:  45000,
		destination: globalBroadcast,
		interfaceID: from.Index,
		ttl:         64,
		payload:     []byte{0xde, 0xad, 0xbe, 0xef},
	}

	tests := []struct {
		name            string
		spoofSource     netip.Addr
		targetOverride  netip.Addr
		wantSource      netip.Addr
		wantSourcePort  int
		wantDestination netip.Addr
	}{
		{
			name:       "preserve sender and translate broadcast",
			wantSource: packet.source, wantSourcePort: packet.sourcePort,
			wantDestination: output.Broadcast,
		},
		{
			name:        "special source uses outgoing IP and relay port",
			spoofSource: spoofLocalPort,
			wantSource:  output.IPv4, wantSourcePort: 30050,
			wantDestination: output.Broadcast,
		},
		{
			name:        "special source keeps sender port",
			spoofSource: spoofLocalSrc,
			wantSource:  output.IPv4, wantSourcePort: packet.sourcePort,
			wantDestination: output.Broadcast,
		},
		{
			name:        "explicit source override",
			spoofSource: netip.MustParseAddr("198.51.100.9"),
			wantSource:  netip.MustParseAddr("198.51.100.9"), wantSourcePort: packet.sourcePort,
			wantDestination: output.Broadcast,
		},
		{
			name:           "broadcast target override",
			targetOverride: globalBroadcast,
			wantSource:     packet.source, wantSourcePort: packet.sourcePort,
			wantDestination: output.Broadcast,
		},
		{
			name:           "unicast target override",
			targetOverride: netip.MustParseAddr("203.0.113.9"),
			wantSource:     packet.source, wantSourcePort: packet.sourcePort,
			wantDestination: netip.MustParseAddr("203.0.113.9"),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := config{relayID: 1, port: 30050, spoofSource: test.spoofSource, targetOverride: test.targetOverride}
			got, err := buildForwardedPacket(cfg, packet, from, output)
			if err != nil {
				t.Fatalf("buildForwardedPacket() error = %v", err)
			}
			if got.source != test.wantSource || got.sourcePort != test.wantSourcePort || got.destination != test.wantDestination {
				t.Errorf("forwarded packet = (%s:%d -> %s), want (%s:%d -> %s)",
					got.source, got.sourcePort, got.destination,
					test.wantSource, test.wantSourcePort, test.wantDestination)
			}
			if len(got.datagram) < ipHeaderLength+udpHeaderLength || got.datagram[8] != 65 {
				t.Fatalf("forwarded datagram has wrong size or relay TTL: % x", got.datagram)
			}
			if !bytes.Equal(got.datagram[ipHeaderLength+udpHeaderLength:], packet.payload) {
				t.Errorf("forwarded payload = % x, want % x", got.datagram[ipHeaderLength+udpHeaderLength:], packet.payload)
			}
		})
	}
}

func TestBuildForwardedPacketPreservesUnicastDestination(t *testing.T) {
	from := interfaceState{Index: 2, Broadcast: netip.MustParseAddr("192.168.10.255"), Ready: true}
	output := interfaceState{Index: 4, IPv4: netip.MustParseAddr("192.168.30.2"), Broadcast: netip.MustParseAddr("192.168.30.255"), Ready: true}
	packet := receivedPacket{
		source: netip.MustParseAddr("192.168.10.50"), sourcePort: 45000,
		destination: netip.MustParseAddr("192.168.10.20"), interfaceID: from.Index,
		payload: []byte("discovery"),
	}

	got, err := buildForwardedPacket(config{relayID: 1, port: 30050}, packet, from, output)
	if err != nil {
		t.Fatalf("buildForwardedPacket() error = %v", err)
	}
	if got.destination != packet.destination {
		t.Errorf("destination = %s, want original %s", got.destination, packet.destination)
	}
}
