package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	pb "task-platform/api/taskplatform/v1"
	transport "task-platform/internal/transport/grpc"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type taskService interface {
	SubmitTask(context.Context, *pb.SubmitTaskRequest, ...grpc.CallOption) (*pb.SubmitTaskResponse, error)
	GetTask(context.Context, *pb.GetTaskRequest, ...grpc.CallOption) (*pb.GetTaskResponse, error)
	CancelTask(context.Context, *pb.CancelTaskRequest, ...grpc.CallOption) (*pb.CancelTaskResponse, error)
}

func execute(parent context.Context, service taskService, command command, wait func(context.Context, time.Duration) error) (*pb.Task, int, error) {
	if command.Name == "watch" {
		if wait == nil {
			wait = waitContext
		}
		watchContext, cancel := context.WithTimeout(parent, command.WatchTimeout)
		defer cancel()
		for {
			task, _, err := execute(watchContext, service, commandWithName(command, "get"), nil)
			if err != nil {
				return nil, 1, err
			}
			switch task.GetState() {
			case "Succeeded":
				return task, 0, nil
			case "Failed", "Cancelled":
				return task, 1, nil
			}
			if err := wait(watchContext, command.WatchInterval); err != nil {
				return nil, 1, fmt.Errorf("watch result unknown; query task state: %w", err)
			}
		}
	}
	requestContext, cancel := context.WithTimeout(parent, command.Connection.RPCTimeout)
	defer cancel()
	var task *pb.Task
	var err error
	switch command.Name {
	case "submit":
		var response *pb.SubmitTaskResponse
		response, err = service.SubmitTask(requestContext, &pb.SubmitTaskRequest{IdempotencyKey: command.IdempotencyKey, TaskType: command.Type, Payload: command.Payload, MaxAttempts: command.MaxAttempts})
		if response != nil {
			task = response.GetTask()
		}
	case "get":
		var response *pb.GetTaskResponse
		response, err = service.GetTask(requestContext, &pb.GetTaskRequest{TaskId: command.TaskID})
		if response != nil {
			task = response.GetTask()
		}
	case "cancel":
		var response *pb.CancelTaskResponse
		response, err = service.CancelTask(requestContext, &pb.CancelTaskRequest{TaskId: command.TaskID})
		if response != nil {
			task = response.GetTask()
		}
	default:
		return nil, 2, fmt.Errorf("execute %s: unsupported command", command.Name)
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded {
			return nil, 1, fmt.Errorf("%s result unknown after timeout; query task state or retry Submit with the identical idempotency key: %w", command.Name, err)
		}
		return nil, 1, fmt.Errorf("%s task: %w", command.Name, err)
	}
	if task == nil {
		return nil, 1, fmt.Errorf("%s task: empty response", command.Name)
	}
	return task, 0, nil
}

func waitContext(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func commandWithName(command command, name string) command {
	command.Name = name
	return command
}

func dial(ctx context.Context, options connectionOptions) (*grpc.ClientConn, taskService, error) {
	connection, err := transport.DialClient(ctx, options.Address, options.CertFile, options.KeyFile, options.CAFile, options.ServerName)
	if err != nil {
		return nil, nil, fmt.Errorf("dial coordinator: %w", err)
	}
	return connection, pb.NewTaskServiceClient(connection), nil
}
