// Copyright 2026 Christopher Chow. See LICENSE and README.md.

package main

import (
	"flag"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultPollInterval = time.Second
	maxUDPPayload       = 65507
	ipHeaderLength      = 20
	udpHeaderLength     = 8
	ttlIDOffset         = 64

	// Linux IPv4 socket options and ancillary message types.
	ipHeaderIncluded = 3
	ipPacketInfo     = 8
	ipReceiveTTL     = 12
	ipTTLMessage     = 2
	soBindToDevice   = 25
	soReusePort      = 15
)

var (
	globalBroadcast = netip.MustParseAddr("255.255.255.255")
	spoofLocalPort  = netip.MustParseAddr("1.1.1.1")
	spoofLocalSrc   = netip.MustParseAddr("1.1.1.2")
)

type stringList []string

func (values *stringList) String() string { return strings.Join(*values, ",") }

func (values *stringList) Set(value string) error {
	*values = append(*values, value)
	return nil
}

type config struct {
	relayID        int
	port           int
	interfaces     []string
	multicast      []netip.Addr
	spoofSource    netip.Addr
	targetOverride netip.Addr
	debug          bool
}

func parseConfig(args []string) (config, error) {
	var cfg config
	var devices, groups stringList
	var spoof, target string
	flags := flag.NewFlagSet("udp-broadcast-relay-redux", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	flags.IntVar(&cfg.relayID, "id", 0, "relay ID (1-99), used for loop prevention")
	flags.IntVar(&cfg.port, "port", 0, "UDP port to relay")
	flags.Var(&devices, "dev", "interface to relay on; may be repeated")
	flags.Var(&groups, "multicast", "IPv4 multicast group to join; may be repeated")
	flags.StringVar(&spoof, "s", "", "override forwarded source address")
	flags.StringVar(&target, "t", "", "override forwarded destination address")
	flags.BoolVar(&cfg.debug, "d", false, "enable packet logging")
	if err := flags.Parse(args); err != nil {
		return cfg, err
	}
	if len(flags.Args()) != 0 {
		return cfg, fmt.Errorf("unexpected arguments: %s", strings.Join(flags.Args(), " "))
	}
	if cfg.relayID < 1 || cfg.relayID > 99 {
		return cfg, fmt.Errorf("relay ID must be between 1 and 99")
	}
	if cfg.port < 1 || cfg.port > 65535 {
		return cfg, fmt.Errorf("port must be between 1 and 65535")
	}
	if len(devices) < 2 {
		return cfg, fmt.Errorf("at least two --dev interfaces are required")
	}
	seen := make(map[string]bool, len(devices))
	for _, device := range devices {
		device = strings.TrimSpace(device)
		if device == "" || seen[device] {
			return cfg, fmt.Errorf("interface names must be non-empty and unique")
		}
		seen[device] = true
		cfg.interfaces = append(cfg.interfaces, device)
	}
	for _, value := range groups {
		group, err := netip.ParseAddr(value)
		if err != nil || !group.Is4() || !group.IsMulticast() {
			return cfg, fmt.Errorf("invalid IPv4 multicast group %q", value)
		}
		cfg.multicast = append(cfg.multicast, group)
	}
	if spoof != "" {
		address, err := parseIPv4(spoof)
		if err != nil {
			return cfg, fmt.Errorf("invalid source override: %w", err)
		}
		cfg.spoofSource = address
	}
	if target != "" {
		address, err := parseIPv4(target)
		if err != nil {
			return cfg, fmt.Errorf("invalid destination override: %w", err)
		}
		cfg.targetOverride = address
	}
	return cfg, nil
}

func parseIPv4(value string) (netip.Addr, error) {
	address, err := netip.ParseAddr(value)
	if err != nil || !address.Is4() {
		return netip.Addr{}, fmt.Errorf("%q is not an IPv4 address", value)
	}
	return address, nil
}

func parseEnvironment(environment map[string]string) (config, error) {
	for _, name := range []string{"RELAY_ID", "BROADCAST_PORT", "INTERFACES"} {
		if strings.TrimSpace(environment[name]) == "" {
			return config{}, fmt.Errorf("%s is required", name)
		}
	}

	relayID, err := strconv.Atoi(strings.TrimSpace(environment["RELAY_ID"]))
	if err != nil {
		return config{}, fmt.Errorf("RELAY_ID must be an integer: %w", err)
	}
	port, err := strconv.Atoi(strings.TrimSpace(environment["BROADCAST_PORT"]))
	if err != nil {
		return config{}, fmt.Errorf("BROADCAST_PORT must be an integer: %w", err)
	}

	args := []string{"--id", strconv.Itoa(relayID), "--port", strconv.Itoa(port)}
	for _, name := range strings.Split(environment["INTERFACES"], ",") {
		name = strings.TrimSpace(name)
		if name != "" {
			args = append(args, "--dev", name)
		}
	}
	if group := strings.TrimSpace(environment["MULTICAST_GROUP"]); group != "" {
		args = append(args, "--multicast", group)
	}
	if source := strings.TrimSpace(environment["SPOOF_SOURCE"]); source != "" {
		args = append(args, "-s", source)
	}
	if target := strings.TrimSpace(environment["TARGET_OVERRIDE"]); target != "" {
		args = append(args, "-t", target)
	}
	if strings.EqualFold(strings.TrimSpace(environment["DEBUG"]), "true") {
		args = append(args, "-d")
	}
	return parseConfig(args)
}

func environmentFromProcess(entries []string) map[string]string {
	environment := make(map[string]string, len(entries))
	for _, entry := range entries {
		name, value, found := strings.Cut(entry, "=")
		if found {
			environment[name] = value
		}
	}
	return environment
}
