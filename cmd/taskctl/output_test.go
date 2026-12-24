package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	pb "task-platform/api/taskplatform/v1"

	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestRenderTextDoesNotExposeTaskBytes(t *testing.T) {
	task := &pb.Task{TaskId: "task-1", TaskType: "echo", State: "Succeeded", Payload: []byte("secret payload"), Result: []byte("secret result"), LastError: []byte("secret error")}
	var output bytes.Buffer
	if err := renderTask(&output, outputText, task); err != nil {
		t.Fatalf("renderTask() error = %v", err)
	}
	text := output.String()
	if !strings.Contains(text, "task_id: task-1") || !strings.Contains(text, "payload_bytes: 14") || strings.Contains(text, "secret") {
		t.Fatalf("text output = %q", text)
	}
}

func TestRenderJSONUsesStableTaskView(t *testing.T) {
	timestamp := time.Date(2026, time.August, 12, 8, 0, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	task := &pb.Task{TaskId: "task-1", Payload: []byte("payload"), CreatedAt: timestamppb.New(timestamp)}
	var output bytes.Buffer
	if err := renderTask(&output, outputJSON, task); err != nil {
		t.Fatalf("renderTask() error = %v", err)
	}
	var got taskView
	if err := json.Unmarshal(output.Bytes(), &got); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if got.TaskID != "task-1" || got.PayloadBase64 != "cGF5bG9hZA==" || got.CreatedAt != "2026-08-12T00:00:00Z" {
		t.Fatalf("JSON view = %#v", got)
	}
}
