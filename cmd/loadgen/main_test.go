package main

import (
	"context"
	"sync"
	"testing"
	"time"

	pb "task-platform/api/taskplatform/v1"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestRunDoesNotCreateReplacementAfterUnknownSubmit(t *testing.T) {
	client := &fakeTaskService{submitErr: status.Error(codes.DeadlineExceeded, "deadline")}
	summary := run(context.Background(), client, config{Tasks: 1, Concurrency: 1, Payload: []byte("echo"), MaxAttempts: 1, RPCTimeout: time.Second, TaskTimeout: time.Second, PollInterval: time.Millisecond}, "test-run")
	if summary.SubmissionUnknown != 1 || summary.Submitted != 0 || client.submitCalls != 1 {
		t.Fatalf("summary = %#v, submit calls = %d; want one unknown submission and one SubmitTask call", summary, client.submitCalls)
	}
}

func TestParseConfigRequiresMTLSAndPositiveBounds(t *testing.T) {
	if _, err := parseConfig([]string{"--ca-file", "ca", "--cert-file", "cert", "--key-file", "key", "--tasks", "0"}); err == nil {
		t.Fatal("parseConfig() error = nil, want rejected zero task count")
	}
	configuration, err := parseConfig([]string{"--ca-file", "ca", "--cert-file", "cert", "--key-file", "key", "--tasks", "2", "--concurrency", "1"})
	if err != nil || configuration.Tasks != 2 || configuration.Concurrency != 1 {
		t.Fatalf("parseConfig() = %#v, %v", configuration, err)
	}
}

func TestRunCompletesBoundedEchoTasks(t *testing.T) {
	client := &fakeTaskService{states: map[string][]string{}}
	summary := run(context.Background(), client, config{Tasks: 8, Concurrency: 3, Payload: []byte("echo"), MaxAttempts: 1, RPCTimeout: time.Second, TaskTimeout: time.Second, PollInterval: time.Millisecond}, "test-run")
	if summary.Submitted != 8 || summary.Succeeded != 8 || summary.Failed != 0 || client.maxActive != 3 {
		t.Fatalf("summary = %#v, max active = %d; want 8 successes and bounded concurrency", summary, client.maxActive)
	}
}

type fakeTaskService struct {
	mu          sync.Mutex
	submitErr   error
	submitCalls int
	active      int
	maxActive   int
	states      map[string][]string
}

func (f *fakeTaskService) SubmitTask(_ context.Context, request *pb.SubmitTaskRequest, _ ...grpc.CallOption) (*pb.SubmitTaskResponse, error) {
	f.beginRequest()
	defer f.endRequest()
	time.Sleep(time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.submitCalls++
	if f.submitErr != nil {
		return nil, f.submitErr
	}
	f.states[request.GetIdempotencyKey()] = []string{"Succeeded"}
	return &pb.SubmitTaskResponse{Task: &pb.Task{TaskId: request.GetIdempotencyKey()}}, nil
}

func (f *fakeTaskService) GetTask(_ context.Context, request *pb.GetTaskRequest, _ ...grpc.CallOption) (*pb.GetTaskResponse, error) {
	f.beginRequest()
	defer f.endRequest()
	time.Sleep(time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	states := f.states[request.GetTaskId()]
	state := states[0]
	f.states[request.GetTaskId()] = states[1:]
	return &pb.GetTaskResponse{Task: &pb.Task{TaskId: request.GetTaskId(), State: state, Result: []byte("echo")}}, nil
}

func (f *fakeTaskService) beginRequest() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active++
	if f.active > f.maxActive {
		f.maxActive = f.active
	}
}

func (f *fakeTaskService) endRequest() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active--
}
