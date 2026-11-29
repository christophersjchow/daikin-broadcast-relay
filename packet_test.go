package main

import (
	"bytes"
	"net/netip"
	"testing"
)

func TestMakeIPv4UDPEncodesRelayDatagram(t *testing.T) {
	got, err := makeIPv4UDP(
		netip.MustParseAddr("192.0.2.1"),
		netip.MustParseAddr("192.0.2.255"),
		40000,
		30050,
		65,
		[]byte{0xde, 0xad, 0xbe, 0xef},
	)
	if err != nil {
		t.Fatalf("makeIPv4UDP() error = %v", err)
	}

	// Known IPv4/UDP encoding for the values above; the IPv4 header checksum
	// is 0xe298, and a zero UDP checksum is valid for IPv4.
	want := []byte{
		0x45, 0x00, 0x00, 0x20, 0x12, 0x34, 0x00, 0x00, 0x41, 0x11, 0xe2, 0x98,
		192, 0, 2, 1, 192, 0, 2, 255,
		0x9c, 0x40, 0x75, 0x62, 0x00, 0x0c, 0x00, 0x00,
		0xde, 0xad, 0xbe, 0xef,
	}
	if !bytes.Equal(got, want) {
		t.Errorf("makeIPv4UDP() = % x, want % x", got, want)
	}
}

func TestMakeIPv4UDPRejectsInvalidInput(t *testing.T) {
	validSource := netip.MustParseAddr("192.0.2.1")
	validDestination := netip.MustParseAddr("192.0.2.255")
	tests := []struct {
		name        string
		source      netip.Addr
		destination netip.Addr
		sourcePort  int
		destPort    int
		ttl         int
		payload     []byte
	}{
		{name: "IPv6 source", source: netip.MustParseAddr("2001:db8::1"), destination: validDestination, sourcePort: 1, destPort: 2, ttl: 65},
		{name: "IPv6 destination", source: validSource, destination: netip.MustParseAddr("2001:db8::2"), sourcePort: 1, destPort: 2, ttl: 65},
		{name: "zero source port", source: validSource, destination: validDestination, sourcePort: 0, destPort: 2, ttl: 65},
		{name: "destination port too large", source: validSource, destination: validDestination, sourcePort: 1, destPort: 65536, ttl: 65},
		{name: "TTL too large", source: validSource, destination: validDestination, sourcePort: 1, destPort: 2, ttl: 256},
		{name: "zero TTL", source: validSource, destination: validDestination, sourcePort: 1, destPort: 2, ttl: 0},
		{name: "payload too large", source: validSource, destination: validDestination, sourcePort: 1, destPort: 2, ttl: 65, payload: make([]byte, maxUDPPayload+1)},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := makeIPv4UDP(test.source, test.destination, test.sourcePort, test.destPort, test.ttl, test.payload); err == nil {
				t.Fatal("makeIPv4UDP() succeeded for invalid input")
			}
		})
	}
}

func TestRelayEchoIsIdentifiedByRelayIDAndTTL(t *testing.T) {
	if !isRelayEcho(receivedPacket{ttl: 65}, 1) {
		t.Fatal("packet with this relay's TTL was not identified as an echo")
	}
	if isRelayEcho(receivedPacket{ttl: 66}, 1) {
		t.Fatal("packet with a different relay TTL was identified as an echo")
	}
}
