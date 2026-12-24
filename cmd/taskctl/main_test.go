package main

import (
	"testing"
	"time"
)

func TestParseCommandSubmit(t *testing.T) {
	command, err := parseCommand([]string{
		"--ca-file", "ca.crt", "--cert-file", "client.crt", "--key-file", "client.key",
		"submit", "--type", "echo", "--idempotency-key", "request-1", "--payload", "hello", "--max-attempts", "3",
	}, nil)
	if err != nil {
		t.Fatalf("parseCommand() error = %v", err)
	}
	if command.Name != "submit" || command.Type != "echo" || command.IdempotencyKey != "request-1" || string(command.Payload) != "hello" || command.MaxAttempts != 3 {
		t.Fatalf("parseCommand() = %#v", command)
	}
	if command.Connection.RPCTimeout != 5*time.Second || command.Connection.Output != outputText {
		t.Fatalf("connection defaults = %#v", command.Connection)
	}
}

func TestParseCommandAllowsExplicitEmptyPayload(t *testing.T) {
	command, err := parseCommand([]string{
		"--ca-file", "ca.crt", "--cert-file", "client.crt", "--key-file", "client.key",
		"submit", "--type", "echo", "--idempotency-key", "request-empty", "--payload=",
	}, nil)
	if err != nil {
		t.Fatalf("parseCommand() error = %v", err)
	}
	if command.Payload == nil || len(command.Payload) != 0 {
		t.Fatalf("payload = %#v, want non-nil empty payload", command.Payload)
	}
}

func TestParseCommandRejectsAmbiguousOrUnsafeInput(t *testing.T) {
	base := []string{"--ca-file", "ca.crt", "--cert-file", "client.crt", "--key-file", "client.key", "submit", "--type", "echo", "--idempotency-key", "request-1"}
	for _, args := range [][]string{
		base,
		append(append([]string{}, base...), "--payload", "one", "--payload-file", "two"),
		append(append([]string{}, base...), "--payload", "one", "--max-attempts", "0"),
		{"--ca-file", "ca.crt", "--cert-file", "client.crt", "--key-file", "client.key", "get"},
		{"--ca-file", "ca.crt", "--cert-file", "client.crt", "--key-file", "client.key", "get", "--output", "yaml", "task-1"},
	} {
		if _, err := parseCommand(args, func(string) ([]byte, error) { return []byte("file"), nil }); err == nil {
			t.Fatalf("parseCommand(%q) error = nil", args)
		}
	}
}
