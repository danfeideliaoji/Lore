package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"
	pb "task-platform/api/taskplatform/v1"
)

type taskView struct {
	TaskID         string  `json:"task_id"`
	IdempotencyKey string  `json:"idempotency_key"`
	TaskType       string  `json:"task_type"`
	PayloadBase64  string  `json:"payload_base64"`
	State          string  `json:"state"`
	Attempt        uint64  `json:"attempt"`
	FencingToken   uint64  `json:"fencing_token"`
	LeaseOwner     string  `json:"lease_owner,omitempty"`
	LeaseExpiresAt *string `json:"lease_expires_at,omitempty"`
	MaxAttempts    uint64  `json:"max_attempts"`
	NextRunAt      *string `json:"next_run_at,omitempty"`
	ResultBase64   string  `json:"result_base64"`
	ErrorBase64    string  `json:"error_base64"`
	Version        uint64  `json:"version"`
	CreatedAt      string  `json:"created_at"`
	UpdatedAt      string  `json:"updated_at"`
}

func renderTask(output io.Writer, format string, task *pb.Task) error {
	if task == nil {
		return fmt.Errorf("task output is required")
	}
	if format == outputJSON {
		return json.NewEncoder(output).Encode(newTaskView(task))
	}
	_, err := fmt.Fprintf(output, "task_id: %s\nidempotency_key: %s\ntype: %s\nstate: %s\nattempt: %d\nfencing_token: %d\nmax_attempts: %d\npayload_bytes: %d\nresult_bytes: %d\nerror_bytes: %d\nversion: %d\ncreated_at: %s\nupdated_at: %s\n", task.GetTaskId(), task.GetIdempotencyKey(), task.GetTaskType(), task.GetState(), task.GetAttempt(), task.GetFencingToken(), task.GetMaxAttempts(), len(task.GetPayload()), len(task.GetResult()), len(task.GetLastError()), task.GetVersion(), formatTimestamp(task.GetCreatedAt()), formatTimestamp(task.GetUpdatedAt()))
	return err
}

func newTaskView(task *pb.Task) taskView {
	view := taskView{
		TaskID:         task.GetTaskId(),
		IdempotencyKey: task.GetIdempotencyKey(),
		TaskType:       task.GetTaskType(),
		PayloadBase64:  base64.StdEncoding.EncodeToString(task.GetPayload()),
		State:          task.GetState(),
		Attempt:        task.GetAttempt(),
		FencingToken:   task.GetFencingToken(),
		LeaseOwner:     task.GetLeaseOwner(),
		MaxAttempts:    task.GetMaxAttempts(),
		ResultBase64:   base64.StdEncoding.EncodeToString(task.GetResult()),
		ErrorBase64:    base64.StdEncoding.EncodeToString(task.GetLastError()),
		Version:        task.GetVersion(),
		CreatedAt:      formatTimestamp(task.GetCreatedAt()),
		UpdatedAt:      formatTimestamp(task.GetUpdatedAt()),
	}
	if timestamp := formatOptionalTimestamp(task.GetLeaseExpiresAt()); timestamp != nil {
		view.LeaseExpiresAt = timestamp
	}
	if timestamp := formatOptionalTimestamp(task.GetNextRunAt()); timestamp != nil {
		view.NextRunAt = timestamp
	}
	return view
}

func formatTimestamp(timestamp *timestamppb.Timestamp) string {
	if timestamp == nil {
		return ""
	}
	return timestamp.AsTime().UTC().Format(time.RFC3339Nano)
}

func formatOptionalTimestamp(timestamp *timestamppb.Timestamp) *string {
	if timestamp == nil {
		return nil
	}
	value := formatTimestamp(timestamp)
	return &value
}
