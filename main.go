// Copyright 2026 Christopher Chow. See LICENSE and README.md.

package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"time"
)

func run(cfg config) error {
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
			log.Printf("interface state changed: %s", describeInterfaces(states))
		}

		closeSenders(senders)
		senders = nil
		groups := states
		if !ready {
			groups = nil
		}
		newReceiver, err := openReceiver(cfg, groups)
		if err != nil {
			log.Printf("could not refresh receive socket: %v", err)
			current, currentReady, applied = states, ready, false
			return
		}
		if ready {
			newSenders, openErr := openSenders(states)
			if openErr != nil {
				_ = syscall.Close(newReceiver)
				log.Printf("interfaces are ready but raw sockets could not be opened: %v", openErr)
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
			log.Printf("relay ready: %s", describeInterfaces(states))
		} else {
			log.Printf("waiting for configured interfaces: %s", describeInterfaces(states))
		}
	}

	log.Printf("starting UDP broadcast relay on port %d with interfaces %s", cfg.port, strings.Join(cfg.interfaces, ","))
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
			log.Printf("receive failed: %v", err)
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
			forward(cfg, packet, current, senders)
		}
	}
}

func main() {
	if runtime.GOOS != "linux" {
		log.Fatalf("this relay requires Linux (current platform: %s)", runtime.GOOS)
	}

	var cfg config
	var err error
	if len(os.Args) > 1 {
		cfg, err = parseConfig(os.Args[1:])
	} else {
		cfg, err = parseEnvironment(environmentFromProcess(os.Environ()))
	}
	if err != nil {
		log.Printf("configuration error: %v", err)
		os.Exit(2)
	}
	if err := run(cfg); err != nil {
		log.Printf("relay stopped: %v", err)
		os.Exit(1)
	}
}
