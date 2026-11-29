// Copyright 2026 Christopher Chow. See LICENSE and README.md.

package main

import (
	"bytes"
	"encoding/json"
	"net/netip"
	"testing"
)

func TestLoggerWritesStructuredJSON(t *testing.T) {
	var output bytes.Buffer
	newLogger(&output, false).Info("relay ready", "port", 30050)

	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatalf("log output is not valid JSON: %v", err)
	}
	for _, key := range []string{"time", "level", "msg", "port"} {
		if _, found := record[key]; !found {
			t.Errorf("log record is missing %q: %v", key, record)
		}
	}
	if got := record["level"]; got != "INFO" {
		t.Errorf("log level = %v, want INFO", got)
	}
	if got := record["msg"]; got != "relay ready" {
		t.Errorf("log message = %v, want relay ready", got)
	}
	if got := record["port"]; got != float64(30050) {
		t.Errorf("port = %v, want 30050", got)
	}
}

func TestLoggerDebugLevelFollowsConfiguration(t *testing.T) {
	var output bytes.Buffer
	newLogger(&output, false).Debug("packet relayed")
	if output.Len() != 0 {
		t.Fatalf("debug log was written with debug disabled: %s", output.String())
	}

	newLogger(&output, true).Debug("packet relayed")
	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatalf("debug output is not valid JSON: %v", err)
	}
	if got := record["level"]; got != "DEBUG" {
		t.Errorf("log level = %v, want DEBUG", got)
	}
}

func TestLoggerSerializesErrorAndInterfaceFields(t *testing.T) {
	var output bytes.Buffer
	logger := newLogger(&output, false)
	logger.Error("interface refresh failed", "error", "socket unavailable", "interfaces", []interfaceState{{
		Name: "eth0", Present: true, Index: 2, OperState: "up", IPv4: netip.MustParseAddr("192.0.2.2"), Prefix: 24, Ready: true,
	}})

	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatalf("log output is not valid JSON: %v", err)
	}
	if got := record["error"]; got != "socket unavailable" {
		t.Errorf("error field = %v, want socket unavailable", got)
	}
	interfaces, ok := record["interfaces"].([]any)
	if !ok || len(interfaces) != 1 {
		t.Fatalf("interfaces field = %v, want one interface", record["interfaces"])
	}
	iface, ok := interfaces[0].(map[string]any)
	if !ok {
		t.Fatalf("interface value = %T, want an object", interfaces[0])
	}
	for _, key := range []string{"name", "if_index", "oper_state", "ipv4", "prefix_length", "ready"} {
		if _, found := iface[key]; !found {
			t.Errorf("interface record is missing %q: %v", key, iface)
		}
	}
}
