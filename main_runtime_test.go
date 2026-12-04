package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

func testReadyInterfaces(secondIndex int) []interfaceState {
	return []interfaceState{
		{
			Name: "eth0", Present: true, Index: 2, Flags: net.FlagUp | net.FlagBroadcast,
			OperState: "up", IPv4: netip.MustParseAddr("192.0.2.2"), Prefix: 24,
			Broadcast: netip.MustParseAddr("192.0.2.255"), Ready: true,
		},
		{
			Name: "eth1", Present: true, Index: secondIndex, Flags: net.FlagUp | net.FlagBroadcast,
			OperState: "up", IPv4: netip.MustParseAddr("198.51.100.2"), Prefix: 24,
			Broadcast: netip.MustParseAddr("198.51.100.255"), Ready: true,
		},
	}
}

func TestSystemRelayRuntimeWiresDependencies(t *testing.T) {
	runtime := systemRelayRuntime()
	if runtime.readInterfaceStates == nil || runtime.openReceiver == nil || runtime.openSenders == nil ||
		runtime.readPacket == nil || runtime.closeReceiver == nil || runtime.closeSenders == nil ||
		runtime.sendPacket == nil || runtime.now == nil || runtime.sleep == nil {
		t.Fatal("systemRelayRuntime() returned an incomplete runtime")
	}
}

func TestRunWithRuntimeRefreshesAfterInterfaceIndexChanges(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clock := time.Unix(1, 0)
	snapshots := [][]interfaceState{testReadyInterfaces(4), testReadyInterfaces(12)}
	readCalls, receiverCalls := 0, 0
	var closedReceivers []int
	var closedSenderCounts []int
	var sentFDs []int
	var sentDestinations []netip.Addr
	runtime := relayRuntime{
		readInterfaceStates: func([]string) ([]interfaceState, bool) {
			readCalls++
			index := readCalls - 1
			if index >= len(snapshots) {
				index = len(snapshots) - 1
			}
			return snapshots[index], true
		},
		openReceiver: func(_ config, _ []interfaceState) (int, error) {
			receiverCalls++
			return 100 + receiverCalls, nil
		},
		openSenders: func(states []interfaceState) ([]sender, error) {
			opened := make([]sender, 0, len(states))
			for _, state := range states {
				opened = append(opened, sender{iface: state, fd: state.Index})
			}
			return opened, nil
		},
		readPacket: func(int) (receivedPacket, error) {
			cancel()
			return receivedPacket{
				source: netip.MustParseAddr("198.51.100.20"), sourcePort: 54321,
				destination: globalBroadcast, interfaceID: 12, ttl: 64, payload: []byte("discovery"),
			}, nil
		},
		closeReceiver: func(fd int) error { closedReceivers = append(closedReceivers, fd); return nil },
		closeSenders:  func(opened []sender) { closedSenderCounts = append(closedSenderCounts, len(opened)) },
		sendPacket: func(fd int, _ []byte, destination netip.Addr) error {
			sentFDs = append(sentFDs, fd)
			sentDestinations = append(sentDestinations, destination)
			return nil
		},
		now:   func() time.Time { return clock },
		sleep: func(time.Duration) {},
	}

	if err := runWithRuntime(ctx, config{relayID: 1, port: 30050, interfaces: []string{"eth0", "eth1"}}, slog.New(slog.NewTextHandler(io.Discard, nil)), runtime); err != nil {
		t.Fatalf("runWithRuntime() error = %v", err)
	}
	if readCalls != 2 || receiverCalls != 2 {
		t.Errorf("interface/receiver refresh calls = %d/%d, want 2/2", readCalls, receiverCalls)
	}
	if !reflect.DeepEqual(closedReceivers, []int{101, 102}) {
		t.Errorf("closed receiver FDs = %v, want [101 102]", closedReceivers)
	}
	if len(sentFDs) != 1 || sentFDs[0] != 2 {
		t.Errorf("sent to FDs = %v, want only the other interface (2)", sentFDs)
	}
	if len(sentDestinations) != 1 || sentDestinations[0] != netip.MustParseAddr("192.0.2.255") {
		t.Errorf("sent destinations = %v, want translated broadcast", sentDestinations)
	}
	if len(closedSenderCounts) < 3 || closedSenderCounts[1] != 2 || closedSenderCounts[len(closedSenderCounts)-1] != 2 {
		t.Errorf("closed sender counts = %v, want old and final sender sets closed", closedSenderCounts)
	}
}

func TestRunWithRuntimeRetriesReceiveSocketAfterFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clock := time.Unix(1, 0)
	openCalls, readCalls := 0, 0
	var output strings.Builder
	var closedReceivers []int
	runtime := relayRuntime{
		readInterfaceStates: func([]string) ([]interfaceState, bool) { return testReadyInterfaces(4), true },
		openReceiver: func(_ config, _ []interfaceState) (int, error) {
			openCalls++
			if openCalls == 1 {
				return -1, errors.New("temporary socket error")
			}
			return 44, nil
		},
		openSenders: func(states []interfaceState) ([]sender, error) {
			return []sender{{iface: states[0], fd: 2}, {iface: states[1], fd: 4}}, nil
		},
		readPacket: func(int) (receivedPacket, error) {
			readCalls++
			cancel()
			return receivedPacket{}, syscall.EAGAIN
		},
		closeReceiver: func(fd int) error { closedReceivers = append(closedReceivers, fd); return nil },
		closeSenders:  func([]sender) {},
		sendPacket:    func(int, []byte, netip.Addr) error { return nil },
		now:           func() time.Time { return clock },
		sleep:         func(duration time.Duration) { clock = clock.Add(duration) },
	}
	logger := slog.New(slog.NewTextHandler(&output, nil))
	if err := runWithRuntime(ctx, config{port: 30050, interfaces: []string{"eth0", "eth1"}}, logger, runtime); err != nil {
		t.Fatalf("runWithRuntime() error = %v", err)
	}
	if openCalls != 2 || readCalls != 1 {
		t.Errorf("open/read calls = %d/%d, want 2/1", openCalls, readCalls)
	}
	if !reflect.DeepEqual(closedReceivers, []int{44}) {
		t.Errorf("closed receiver FDs = %v, want [44]", closedReceivers)
	}
	if !strings.Contains(output.String(), "could not refresh receive socket") {
		t.Errorf("logs = %q, want receive socket refresh error", output.String())
	}
}

func TestRunWithRuntimeRetriesSenderSetupAndClosesFailedReceiver(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clock := time.Unix(1, 0)
	receiverCalls, senderCalls := 0, 0
	var closedReceivers []int
	var output strings.Builder
	runtime := relayRuntime{
		readInterfaceStates: func([]string) ([]interfaceState, bool) { return testReadyInterfaces(4), true },
		openReceiver: func(_ config, _ []interfaceState) (int, error) {
			receiverCalls++
			return 50 + receiverCalls, nil
		},
		openSenders: func(states []interfaceState) ([]sender, error) {
			senderCalls++
			if senderCalls == 1 {
				return nil, errors.New("raw socket unavailable")
			}
			return []sender{{iface: states[0], fd: 2}, {iface: states[1], fd: 4}}, nil
		},
		readPacket: func(int) (receivedPacket, error) {
			cancel()
			return receivedPacket{}, errInvalidPacket
		},
		closeReceiver: func(fd int) error { closedReceivers = append(closedReceivers, fd); return nil },
		closeSenders:  func([]sender) {},
		sendPacket:    func(int, []byte, netip.Addr) error { return nil },
		now:           func() time.Time { return clock },
		sleep:         func(duration time.Duration) { clock = clock.Add(duration) },
	}
	logger := slog.New(slog.NewTextHandler(&output, nil))
	if err := runWithRuntime(ctx, config{port: 30050, interfaces: []string{"eth0", "eth1"}}, logger, runtime); err != nil {
		t.Fatalf("runWithRuntime() error = %v", err)
	}
	if receiverCalls != 2 || senderCalls != 2 {
		t.Errorf("receiver/sender setup calls = %d/%d, want 2/2", receiverCalls, senderCalls)
	}
	if !reflect.DeepEqual(closedReceivers, []int{51, 52}) {
		t.Errorf("closed receiver FDs = %v, want failed and final receivers [51 52]", closedReceivers)
	}
	if !strings.Contains(output.String(), "could not open raw sockets for ready interfaces") {
		t.Errorf("logs = %q, want raw socket setup error", output.String())
	}
}

func TestRunWithRuntimeWaitsUntilInterfacesAreReady(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	state := interfaceState{Name: "eth1", Present: true, Index: 4, Ready: false}
	openSendersCalled, sendCalled := false, false
	var output strings.Builder
	runtime := relayRuntime{
		readInterfaceStates: func([]string) ([]interfaceState, bool) { return []interfaceState{state}, false },
		openReceiver: func(_ config, states []interfaceState) (int, error) {
			if len(states) != 0 {
				t.Errorf("openReceiver() states = %#v, want no multicast interfaces while not ready", states)
			}
			return 60, nil
		},
		openSenders: func([]interfaceState) ([]sender, error) {
			openSendersCalled = true
			return nil, nil
		},
		readPacket: func(int) (receivedPacket, error) {
			cancel()
			return receivedPacket{interfaceID: 4}, nil
		},
		closeReceiver: func(int) error { return nil },
		closeSenders:  func([]sender) {},
		sendPacket:    func(int, []byte, netip.Addr) error { sendCalled = true; return nil },
		now:           time.Now,
		sleep:         func(time.Duration) {},
	}
	logger := slog.New(slog.NewTextHandler(&output, nil))
	if err := runWithRuntime(ctx, config{port: 30050, interfaces: []string{"eth1"}}, logger, runtime); err != nil {
		t.Fatalf("runWithRuntime() error = %v", err)
	}
	if openSendersCalled || sendCalled {
		t.Errorf("openSenders/sendPacket = %t/%t, want both false until interfaces are ready", openSendersCalled, sendCalled)
	}
	if !strings.Contains(output.String(), "waiting for configured interfaces") {
		t.Errorf("logs = %q, want waiting state", output.String())
	}
}

func TestRunWithRuntimeContinuesAfterTransientReceiveError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	readCalls, sleeps, sends := 0, 0, 0
	var output strings.Builder
	state := testReadyInterfaces(4)
	runtime := relayRuntime{
		readInterfaceStates: func([]string) ([]interfaceState, bool) { return state, true },
		openReceiver:        func(config, []interfaceState) (int, error) { return 70, nil },
		openSenders: func(states []interfaceState) ([]sender, error) {
			return []sender{{iface: states[0], fd: 2}, {iface: states[1], fd: 4}}, nil
		},
		readPacket: func(int) (receivedPacket, error) {
			readCalls++
			if readCalls == 1 {
				return receivedPacket{}, errors.New("temporary receive failure")
			}
			cancel()
			return receivedPacket{
				source: netip.MustParseAddr("192.0.2.10"), sourcePort: 54321,
				destination: globalBroadcast, interfaceID: 2, ttl: 64, payload: []byte("hello"),
			}, nil
		},
		closeReceiver: func(int) error { return nil },
		closeSenders:  func([]sender) {},
		sendPacket:    func(int, []byte, netip.Addr) error { sends++; return nil },
		now:           time.Now,
		sleep:         func(time.Duration) { sleeps++ },
	}
	logger := slog.New(slog.NewTextHandler(&output, nil))
	if err := runWithRuntime(ctx, config{relayID: 1, port: 30050, interfaces: []string{"eth0", "eth1"}}, logger, runtime); err != nil {
		t.Fatalf("runWithRuntime() error = %v", err)
	}
	if readCalls != 2 || sleeps != 1 || sends != 1 {
		t.Errorf("read/sleep/send counts = %d/%d/%d, want 2/1/1", readCalls, sleeps, sends)
	}
	if !strings.Contains(output.String(), "receive failed") {
		t.Errorf("logs = %q, want receive failure", output.String())
	}
}
