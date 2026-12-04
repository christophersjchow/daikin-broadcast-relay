// Copyright 2026 Christopher Chow. See LICENSE and README.md.

package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"os/signal"
	"reflect"
	"runtime"
	"syscall"
	"time"
)

func run(cfg config, logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runWithRuntime(ctx, cfg, logger, systemRelayRuntime())
}

type relayRuntime struct {
	readInterfaceStates func([]string) ([]interfaceState, bool)
	openReceiver        func(config, []interfaceState) (int, error)
	openSenders         func([]interfaceState) ([]sender, error)
	readPacket          func(int) (receivedPacket, error)
	closeReceiver       func(int) error
	closeSenders        func([]sender)
	sendPacket          func(int, []byte, netip.Addr) error
	now                 func() time.Time
	sleep               func(time.Duration)
}

func systemRelayRuntime() relayRuntime {
	return relayRuntime{
		readInterfaceStates: readInterfaceStates,
		openReceiver:        openReceiver,
		openSenders:         openSenders,
		readPacket:          readPacket,
		closeReceiver:       syscall.Close,
		closeSenders:        closeSenders,
		sendPacket:          sendPacket,
		now:                 time.Now,
		sleep:               time.Sleep,
	}
}

func runWithRuntime(ctx context.Context, cfg config, logger *slog.Logger, runtime relayRuntime) error {

	receiver := -1
	var senders []sender
	var current []interfaceState
	currentReady := false
	applied := false
	nextPoll := time.Time{}
	defer func() {
		if receiver >= 0 {
			_ = runtime.closeReceiver(receiver)
		}
		runtime.closeSenders(senders)
	}()

	refresh := func() {
		states, ready := runtime.readInterfaceStates(cfg.interfaces)
		if !shouldRefreshInterfaces(current, states, currentReady, ready, applied) {
			return
		}
		if !reflect.DeepEqual(states, current) || ready != currentReady || !applied {
			logger.Info("interface state changed", "interfaces", states, "ready", ready)
		}

		runtime.closeSenders(senders)
		senders = nil
		groups := states
		if !ready {
			groups = nil
		}
		newReceiver, err := runtime.openReceiver(cfg, groups)
		if err != nil {
			logger.Error("could not refresh receive socket", "error", err.Error(), "interfaces", states)
			current, currentReady, applied = states, ready, false
			return
		}
		if ready {
			newSenders, openErr := runtime.openSenders(states)
			if openErr != nil {
				_ = runtime.closeReceiver(newReceiver)
				logger.Error("could not open raw sockets for ready interfaces", "error", openErr.Error(), "interfaces", states)
				current, currentReady, applied = states, ready, false
				return
			}
			senders = newSenders
		}
		if receiver >= 0 {
			_ = runtime.closeReceiver(receiver)
		}
		receiver = newReceiver
		current, currentReady, applied = states, ready, true
		if ready {
			logger.Info("relay ready", "interfaces", states)
		} else {
			logger.Info("waiting for configured interfaces", "interfaces", states)
		}
	}

	logger.Info("starting UDP broadcast relay", "port", cfg.port, "interfaces", cfg.interfaces)
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		if runtime.now().After(nextPoll) {
			refresh()
			nextPoll = runtime.now().Add(defaultPollInterval)
		}
		if receiver < 0 {
			runtime.sleep(100 * time.Millisecond)
			continue
		}

		packet, err := runtime.readPacket(receiver)
		if err != nil {
			if isReceiveTimeout(err) || errors.Is(err, errInvalidPacket) {
				continue
			}
			logger.Error("receive failed", "error", err.Error())
			runtime.sleep(100 * time.Millisecond)
			continue
		}
		if !applied || !currentReady {
			continue
		}
		if _, found := managedInterface(current, packet.interfaceID); !found {
			// A new ifindex on an incoming configured VLAN is the symptom that
			// used to be discarded forever. Refresh immediately, then handle this
			// datagram against the new interface snapshot.
			refresh()
		}
		if applied && currentReady {
			forward(logger, cfg, packet, current, senders, runtime.sendPacket)
		}
	}
}

func main() {
	os.Exit(runMain(os.Args[1:], os.Environ(), runtime.GOOS, os.Stdout))
}

func runMain(args, environment []string, goos string, output io.Writer) int {
	logger := newLogger(output, false)
	if goos != "linux" {
		logger.Error("this relay requires Linux", "platform", goos)
		return 1
	}

	var cfg config
	var err error
	if len(args) > 0 {
		cfg, err = parseConfig(args)
	} else {
		cfg, err = parseEnvironment(environmentFromProcess(environment))
	}
	if err != nil {
		logger.Error("configuration error", "error", err.Error())
		return 2
	}
	logger = newLogger(output, cfg.debug)
	if err := run(cfg, logger); err != nil {
		logger.Error("relay stopped", "error", err.Error())
		return 1
	}
	return 0
}
