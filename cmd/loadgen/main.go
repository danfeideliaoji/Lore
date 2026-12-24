// loadgen submits and observes bounded concurrent echo tasks through the public mTLS API.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	pb "task-platform/api/taskplatform/v1"
	transport "task-platform/internal/transport/grpc"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type config struct {
	Address      string
	CAFile       string
	CertFile     string
	KeyFile      string
	ServerName   string
	RPCTimeout   time.Duration
	Tasks        int
	Concurrency  int
	TaskTimeout  time.Duration
	PollInterval time.Duration
	Payload      []byte
	MaxAttempts  uint64
}

type summary struct {
	TasksRequested     int     `json:"tasks_requested"`
	Submitted          int     `json:"submitted"`
	Succeeded          int     `json:"succeeded"`
	Failed             int     `json:"failed"`
	Cancelled          int     `json:"cancelled"`
	SubmissionUnknown  int     `json:"submission_unknown"`
	RequestErrors      int     `json:"request_errors"`
	Elapsed            string  `json:"elapsed"`
	SubmitPerSecond    float64 `json:"submit_per_second"`
	CompletedPerSecond float64 `json:"completed_per_second"`
}

type taskService interface {
	SubmitTask(context.Context, *pb.SubmitTaskRequest, ...grpc.CallOption) (*pb.SubmitTaskResponse, error)
	GetTask(context.Context, *pb.GetTaskRequest, ...grpc.CallOption) (*pb.GetTaskResponse, error)
}

type outcome int

type taskOutcome struct {
	submitted bool
	state     outcome
}

const (
	requestError outcome = iota
	submissionUnknown
	succeeded
	failed
	cancelled
)

func main() {
	configuration, err := parseConfig(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	prefix, err := runPrefix()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	dialContext, cancel := context.WithTimeout(context.Background(), configuration.RPCTimeout)
	defer cancel()
	connection, service, err := dial(dialContext, configuration)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer connection.Close()
	if err := json.NewEncoder(os.Stdout).Encode(run(context.Background(), service, configuration, prefix)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func parseConfig(args []string) (config, error) {
	flags := flag.NewFlagSet("loadgen", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	result := config{Address: "127.0.0.1:18443", ServerName: "localhost", RPCTimeout: 5 * time.Second, Tasks: 100, Concurrency: 10, TaskTimeout: time.Minute, PollInterval: 100 * time.Millisecond, Payload: []byte("loadgen"), MaxAttempts: 1}
	var payload string
	flags.StringVar(&result.Address, "addr", result.Address, "Coordinator address")
	flags.StringVar(&result.CAFile, "ca-file", "", "CA certificate")
	flags.StringVar(&result.CertFile, "cert-file", "", "client certificate")
	flags.StringVar(&result.KeyFile, "key-file", "", "client private key")
	flags.StringVar(&result.ServerName, "server-name", result.ServerName, "TLS server name")
	flags.DurationVar(&result.RPCTimeout, "rpc-timeout", result.RPCTimeout, "per RPC timeout")
	flags.IntVar(&result.Tasks, "tasks", result.Tasks, "logical echo tasks")
	flags.IntVar(&result.Concurrency, "concurrency", result.Concurrency, "bounded submitting and polling workers")
	flags.DurationVar(&result.TaskTimeout, "task-timeout", result.TaskTimeout, "per task polling timeout")
	flags.DurationVar(&result.PollInterval, "poll-interval", result.PollInterval, "task state poll interval")
	flags.StringVar(&payload, "payload", string(result.Payload), "echo payload")
	flags.Uint64Var(&result.MaxAttempts, "max-attempts", result.MaxAttempts, "maximum task attempts")
	if err := flags.Parse(args); err != nil {
		return config{}, fmt.Errorf("parse flags: %w", err)
	}
	result.Payload = []byte(payload)
	if flags.NArg() != 0 || strings.TrimSpace(result.CAFile) == "" || strings.TrimSpace(result.CertFile) == "" || strings.TrimSpace(result.KeyFile) == "" || result.RPCTimeout <= 0 || result.Tasks <= 0 || result.Concurrency <= 0 || result.TaskTimeout <= 0 || result.PollInterval <= 0 || result.MaxAttempts == 0 {
		return config{}, errors.New("mTLS files, positive timeouts, --tasks, --concurrency, --task-timeout, --poll-interval, and --max-attempts are required")
	}
	return result, nil
}

func dial(ctx context.Context, configuration config) (*grpc.ClientConn, taskService, error) {
	connection, err := transport.DialClient(ctx, configuration.Address, configuration.CertFile, configuration.KeyFile, configuration.CAFile, configuration.ServerName)
	if err != nil {
		return nil, nil, fmt.Errorf("dial coordinator: %w", err)
	}
	return connection, pb.NewTaskServiceClient(connection), nil
}

func run(ctx context.Context, service taskService, configuration config, prefix string) summary {
	started := time.Now()
	jobs := make(chan int)
	outcomes := make(chan taskOutcome, configuration.Concurrency)
	var workers sync.WaitGroup
	for range configuration.Concurrency {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for index := range jobs {
				outcomes <- runTask(ctx, service, configuration, fmt.Sprintf("%s-%d", prefix, index))
			}
		}()
	}
	go func() {
		defer close(jobs)
		for index := range configuration.Tasks {
			select {
			case <-ctx.Done():
				return
			case jobs <- index:
			}
		}
	}()
	go func() {
		workers.Wait()
		close(outcomes)
	}()
	result := summary{TasksRequested: configuration.Tasks}
	for item := range outcomes {
		if item.submitted {
			result.Submitted++
		}
		switch item.state {
		case succeeded:
			result.Succeeded++
		case failed:
			result.Failed++
		case cancelled:
			result.Cancelled++
		case submissionUnknown:
			result.SubmissionUnknown++
		default:
			result.RequestErrors++
		}
	}
	elapsed := time.Since(started)
	result.Elapsed = elapsed.String()
	seconds := elapsed.Seconds()
	if seconds > 0 {
		result.SubmitPerSecond = float64(result.Submitted) / seconds
		result.CompletedPerSecond = float64(result.Succeeded+result.Failed+result.Cancelled) / seconds
	}
	return result
}

func runTask(ctx context.Context, service taskService, configuration config, idempotencyKey string) taskOutcome {
	submitContext, cancel := context.WithTimeout(ctx, configuration.RPCTimeout)
	response, err := service.SubmitTask(submitContext, &pb.SubmitTaskRequest{IdempotencyKey: idempotencyKey, TaskType: "echo", Payload: configuration.Payload, MaxAttempts: configuration.MaxAttempts})
	cancel()
	if err != nil {
		if isDeadline(err) {
			return taskOutcome{state: submissionUnknown}
		}
		return taskOutcome{state: requestError}
	}
	if response.GetTask().GetTaskId() == "" {
		return taskOutcome{state: requestError}
	}
	taskContext, cancel := context.WithTimeout(ctx, configuration.TaskTimeout)
	defer cancel()
	for {
		requestContext, requestCancel := context.WithTimeout(taskContext, configuration.RPCTimeout)
		current, err := service.GetTask(requestContext, &pb.GetTaskRequest{TaskId: response.GetTask().GetTaskId()})
		requestCancel()
		if err != nil || current.GetTask() == nil {
			return taskOutcome{submitted: true, state: requestError}
		}
		switch current.GetTask().GetState() {
		case "Succeeded":
			if string(current.GetTask().GetResult()) != string(configuration.Payload) {
				return taskOutcome{submitted: true, state: requestError}
			}
			return taskOutcome{submitted: true, state: succeeded}
		case "Failed":
			return taskOutcome{submitted: true, state: failed}
		case "Cancelled":
			return taskOutcome{submitted: true, state: cancelled}
		}
		if !wait(taskContext, configuration.PollInterval) {
			return taskOutcome{submitted: true, state: requestError}
		}
	}
}

func isDeadline(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || status.Code(err) == codes.DeadlineExceeded
}

func wait(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func runPrefix() (string, error) {
	bytes := make([]byte, 12)
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("generate run ID: %w", err)
	}
	return "loadgen-" + hex.EncodeToString(bytes), nil
}
