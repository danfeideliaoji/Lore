package redis

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	miniredis "github.com/alicebob/miniredis/v2"
	redisclient "github.com/redis/go-redis/v9"
)

func TestIndexStoresDueTasksByUTCUnixMilliseconds(t *testing.T) {
	server := miniredis.RunT(t)
	client := redisclient.NewClient(&redisclient.Options{Addr: server.Addr()})
	defer client.Close()
	index, err := New(client, "task-platform:due", time.Second)
	if err != nil {
		t.Fatalf("New() error = %v, want nil", err)
	}
	now := time.Date(2026, time.August, 10, 7, 4, 5, 678000000, time.FixedZone("UTC+8", 8*60*60))
	if err := index.UpsertDue(t.Context(), "task-123", now); err != nil {
		t.Fatalf("UpsertDue() error = %v, want nil", err)
	}
	score, err := client.ZScore(t.Context(), "task-platform:due", "task-123").Result()
	if err != nil {
		t.Fatal(err)
	}
	if want := float64(now.UTC().UnixMilli()); score != want {
		t.Fatalf("score = %.0f, want %.0f", score, want)
	}
	if err := index.Remove(t.Context(), "task-123"); err != nil {
		t.Fatalf("Remove() error = %v, want nil", err)
	}
	if server.Exists("task-platform:due") {
		t.Fatal("due member remains after Remove()")
	}
}

func TestIndexBoundsEveryRedisOperation(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		connection, acceptErr := listener.Accept()
		if acceptErr == nil {
			accepted <- connection
		}
	}()
	client := redisclient.NewClient(&redisclient.Options{Addr: listener.Addr().String()})
	defer client.Close()
	index, err := New(client, "task-platform:due", 10*time.Millisecond)
	if err != nil {
		t.Fatalf("New() error = %v, want nil", err)
	}
	if err := index.UpsertDue(t.Context(), "task-123", time.Now()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("UpsertDue() error = %v, want deadline exceeded", err)
	}
	connection := <-accepted
	defer connection.Close()
}
