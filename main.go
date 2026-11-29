// Copyright 2026 Christopher Chow. See LICENSE and README.md.

package main

import (
	"context"
	"errors"
	"log/slog"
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

	receiver := -1
	var senders []sender
	var current []interfaceState
	currentReady := false
	applied := false
	nextPoll := time.Time{}
	defer func() {
		if receiver >= 0 {
			_ = syscall.Close(receiver)
		}
		closeSenders(senders)
	}()

	refresh := func() {
		states, ready := readInterfaceStates(cfg.interfaces)
		if !shouldRefreshInterfaces(current, states, currentReady, ready, applied) {
			return
		}
		if !reflect.DeepEqual(states, current) || ready != currentReady || !applied {
			logger.Info("interface state changed", "interfaces", states, "ready", ready)
		}

		closeSenders(senders)
		senders = nil
		groups := states
		if !ready {
			groups = nil
		}
		newReceiver, err := openReceiver(cfg, groups)
		if err != nil {
			logger.Error("could not refresh receive socket", "error", err.Error(), "interfaces", states)
			current, currentReady, applied = states, ready, false
			return
		}
		if ready {
			newSenders, openErr := openSenders(states)
			if openErr != nil {
				_ = syscall.Close(newReceiver)
				logger.Error("could not open raw sockets for ready interfaces", "error", openErr.Error(), "interfaces", states)
				current, currentReady, applied = states, ready, false
				return
			}
			senders = newSenders
		}
		if receiver >= 0 {
			_ = syscall.Close(receiver)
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
		if time.Now().After(nextPoll) {
			refresh()
			nextPoll = time.Now().Add(defaultPollInterval)
		}
		if receiver < 0 {
			time.Sleep(100 * time.Millisecond)
			continue
		}

		packet, err := readPacket(receiver)
		if err != nil {
			if isReceiveTimeout(err) || errors.Is(err, errInvalidPacket) {
				continue
			}
			logger.Error("receive failed", "error", err.Error())
			time.Sleep(100 * time.Millisecond)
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
			forward(logger, cfg, packet, current, senders)
		}
	}
}

func main() {
	logger := newLogger(os.Stdout, false)
	if runtime.GOOS != "linux" {
		logger.Error("this relay requires Linux", "platform", runtime.GOOS)
		os.Exit(1)
	}

	var cfg config
	var err error
	if len(os.Args) > 1 {
		cfg, err = parseConfig(os.Args[1:])
	} else {
		cfg, err = parseEnvironment(environmentFromProcess(os.Environ()))
	}
	if err != nil {
		logger.Error("configuration error", "error", err.Error())
		os.Exit(2)
	}
	logger = newLogger(os.Stdout, cfg.debug)
	if err := run(cfg, logger); err != nil {
		logger.Error("relay stopped", "error", err.Error())
		os.Exit(1)
	}
}
