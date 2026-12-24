package main

import (
	"context"
	"strings"
	"testing"
	"time"

	pb "task-platform/api/taskplatform/v1"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestExecuteMapsManagementCommands(t *testing.T) {
	client := &recordingClient{task: &pb.Task{TaskId: "task-1", State: "Pending"}}
	for _, command := range []command{
		{Name: "submit", Type: "echo", IdempotencyKey: "request-1", Payload: []byte("hello"), MaxAttempts: 2, Connection: connectionOptions{RPCTimeout: time.Second}},
		{Name: "get", TaskID: "task-1", Connection: connectionOptions{RPCTimeout: time.Second}},
		{Name: "cancel", TaskID: "task-1", Connection: connectionOptions{RPCTimeout: time.Second}},
	} {
		if _, exitCode, err := execute(t.Context(), client, command, waitContext); err != nil || exitCode != 0 {
			t.Fatalf("execute(%s) = exit %d, error %v", command.Name, exitCode, err)
		}
	}
	if client.submit == nil || client.submit.GetIdempotencyKey() != "request-1" || string(client.submit.GetPayload()) != "hello" || client.getTaskID != "task-1" || client.cancelTaskID != "task-1" {
		t.Fatalf("recorded requests = %#v", client)
	}
}

func TestExecuteWatchStopsAtTerminalState(t *testing.T) {
	client := &recordingClient{getTasks: []*pb.Task{{TaskId: "task-1", State: "Running"}, {TaskId: "task-1", State: "Succeeded"}}}
	command := command{Name: "watch", TaskID: "task-1", WatchTimeout: time.Second, WatchInterval: time.Millisecond, Connection: connectionOptions{RPCTimeout: time.Second}}
	task, exitCode, err := execute(t.Context(), client, command, func(context.Context, time.Duration) error { return nil })
	if err != nil || exitCode != 0 || task.GetState() != "Succeeded" || client.getCalls != 2 {
		t.Fatalf("execute(watch) = %#v, exit %d, error %v, calls %d", task, exitCode, err, client.getCalls)
	}
}

func TestExecuteWatchReturnsNonzeroForFailedTask(t *testing.T) {
	client := &recordingClient{getTasks: []*pb.Task{{TaskId: "task-1", State: "Failed"}}}
	command := command{Name: "watch", TaskID: "task-1", WatchTimeout: time.Second, WatchInterval: time.Millisecond, Connection: connectionOptions{RPCTimeout: time.Second}}
	task, exitCode, err := execute(t.Context(), client, command, func(context.Context, time.Duration) error { return nil })
	if err != nil || exitCode != 1 || task.GetState() != "Failed" {
		t.Fatalf("execute(watch) = %#v, exit %d, error %v", task, exitCode, err)
	}
}

func TestExecuteExplainsTimeoutAsUnknown(t *testing.T) {
	client := &recordingClient{getError: status.Error(codes.DeadlineExceeded, "deadline")}
	command := command{Name: "get", TaskID: "task-1", Connection: connectionOptions{RPCTimeout: time.Second}}
	_, exitCode, err := execute(t.Context(), client, command, nil)
	if exitCode != 1 || err == nil || status.Code(err) != codes.DeadlineExceeded || !strings.Contains(err.Error(), "result unknown") {
		t.Fatalf("execute(get) = exit %d, error %v", exitCode, err)
	}
}

type recordingClient struct {
	task         *pb.Task
	getTasks     []*pb.Task
	getCalls     int
	getError     error
	submit       *pb.SubmitTaskRequest
	getTaskID    string
	cancelTaskID string
}

func (c *recordingClient) SubmitTask(_ context.Context, request *pb.SubmitTaskRequest, _ ...grpc.CallOption) (*pb.SubmitTaskResponse, error) {
	c.submit = request
	return &pb.SubmitTaskResponse{Task: c.task, Created: true}, nil
}

func (c *recordingClient) GetTask(_ context.Context, request *pb.GetTaskRequest, _ ...grpc.CallOption) (*pb.GetTaskResponse, error) {
	c.getTaskID = request.GetTaskId()
	c.getCalls++
	if c.getError != nil {
		return nil, c.getError
	}
	if len(c.getTasks) > 0 {
		task := c.getTasks[0]
		c.getTasks = c.getTasks[1:]
		return &pb.GetTaskResponse{Task: task}, nil
	}
	return &pb.GetTaskResponse{Task: c.task}, nil
}

func (c *recordingClient) CancelTask(_ context.Context, request *pb.CancelTaskRequest, _ ...grpc.CallOption) (*pb.CancelTaskResponse, error) {
	c.cancelTaskID = request.GetTaskId()
	return &pb.CancelTaskResponse{Task: c.task}, nil
}
