package e2e

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	pb "task-platform/api/taskplatform/v1"
	"task-platform/internal/domain"

	_ "github.com/go-sql-driver/mysql"
	redisclient "github.com/redis/go-redis/v9"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
)

const (
	e2eAddressEnvironment = "TASK_PLATFORM_E2E_COORDINATOR_ADDR"
	e2eCertDirEnvironment = "TASK_PLATFORM_E2E_CERT_DIR"
	e2eRedisEnvironment   = "TASK_PLATFORM_E2E_REDIS_ADDR"
	e2eMySQLEnvironment   = "TASK_PLATFORM_E2E_MYSQL_DSN"
)

func TestComposeEchoTaskEventuallySucceeds(t *testing.T) {
	address := os.Getenv(e2eAddressEnvironment)
	certificateDirectory := os.Getenv(e2eCertDirEnvironment)
	if address == "" || certificateDirectory == "" {
		t.Skipf("set %s and %s to run Compose end-to-end tests", e2eAddressEnvironment, e2eCertDirEnvironment)
	}
	tlsConfig, err := loadWorkerTLS(certificateDirectory)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	connection, err := grpc.DialContext(ctx, address, grpc.WithBlock(), grpc.WithTransportCredentials(credentials.NewTLS(tlsConfig)))
	if err != nil {
		t.Fatalf("dial coordinator: %v", err)
	}
	defer connection.Close()
	service := pb.NewTaskServiceClient(connection)
	payload := []byte("compose-e2e-echo")
	created, err := service.SubmitTask(ctx, &pb.SubmitTaskRequest{
		IdempotencyKey: fmt.Sprintf("compose-e2e-%d", time.Now().UnixNano()),
		TaskType:       "echo",
		Payload:        payload,
		MaxAttempts:    1,
	})
	if err != nil {
		t.Fatalf("SubmitTask() error = %v, want nil", err)
	}
	if !created.GetCreated() || created.GetTask() == nil {
		t.Fatalf("SubmitTask() = %#v, want a new task", created)
	}
	for {
		task, err := service.GetTask(ctx, &pb.GetTaskRequest{TaskId: created.GetTask().GetTaskId()})
		if err != nil {
			t.Fatalf("GetTask() error = %v, want nil", err)
		}
		if task.GetTask().GetState() == string(domain.Succeeded) {
			if string(task.GetTask().GetResult()) != string(payload) {
				t.Fatalf("result = %q, want %q", task.GetTask().GetResult(), payload)
			}
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("task %q did not succeed before deadline; last state %q", created.GetTask().GetTaskId(), task.GetTask().GetState())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func TestComposeRedisLossIsRebuiltFromMySQL(t *testing.T) {
	address := os.Getenv(e2eAddressEnvironment)
	certificateDirectory := os.Getenv(e2eCertDirEnvironment)
	redisAddress := os.Getenv(e2eRedisEnvironment)
	if address == "" || certificateDirectory == "" || redisAddress == "" {
		t.Skipf("set %s, %s, and %s to run Compose Redis recovery tests", e2eAddressEnvironment, e2eCertDirEnvironment, e2eRedisEnvironment)
	}
	tlsConfig, err := loadWorkerTLS(certificateDirectory)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	connection, err := grpc.DialContext(ctx, address, grpc.WithBlock(), grpc.WithTransportCredentials(credentials.NewTLS(tlsConfig)))
	if err != nil {
		t.Fatalf("dial coordinator: %v", err)
	}
	defer connection.Close()
	service := pb.NewTaskServiceClient(connection)
	created, err := service.SubmitTask(ctx, &pb.SubmitTaskRequest{
		IdempotencyKey: fmt.Sprintf("compose-redis-recovery-%d", time.Now().UnixNano()),
		TaskType:       "not-handled-by-worker",
		Payload:        []byte("persistent-task"),
		MaxAttempts:    1,
	})
	if err != nil {
		t.Fatalf("SubmitTask() error = %v, want nil", err)
	}
	if created.GetTask() == nil || created.GetTask().GetState() != string(domain.Pending) {
		t.Fatalf("created task = %#v, want pending", created.GetTask())
	}
	redis := redisclient.NewClient(&redisclient.Options{Addr: redisAddress})
	defer redis.Close()
	if err := redis.FlushDB(ctx).Err(); err != nil {
		t.Fatalf("flush Redis: %v", err)
	}
	stored, err := service.GetTask(ctx, &pb.GetTaskRequest{TaskId: created.GetTask().GetTaskId()})
	if err != nil {
		t.Fatalf("GetTask() after Redis loss error = %v", err)
	}
	if stored.GetTask().GetState() != string(domain.Pending) {
		t.Fatalf("MySQL task state after Redis loss = %q, want Pending", stored.GetTask().GetState())
	}
	for {
		_, err := redis.ZScore(ctx, "task-platform:due", created.GetTask().GetTaskId()).Result()
		if err == nil {
			return
		}
		if err != redisclient.Nil {
			t.Fatalf("check rebuilt Redis member: %v", err)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("task %q was not rebuilt in Redis before deadline", created.GetTask().GetTaskId())
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func TestComposeExpiredLeaseRejectsLateResultAndAllowsNewAttempt(t *testing.T) {
	testExpiredLeaseRejectsLateResultAndAllowsNewAttempt(t)
}

func TestRemoteExpiredLeaseRejectsLateResultAndAllowsNewAttempt(t *testing.T) {
	if os.Getenv("TASK_PLATFORM_REMOTE_FENCING") != "1" {
		t.Skip("set TASK_PLATFORM_REMOTE_FENCING=1 to run the remote fencing probe")
	}
	testExpiredLeaseRejectsLateResultAndAllowsNewAttempt(t)
}

func testExpiredLeaseRejectsLateResultAndAllowsNewAttempt(t *testing.T) {
	t.Helper()
	service, connection, ctx := composeService(t, 15*time.Second)
	defer connection.Close()
	created, err := service.SubmitTask(ctx, &pb.SubmitTaskRequest{
		IdempotencyKey: fmt.Sprintf("compose-lease-expiry-%d", time.Now().UnixNano()),
		TaskType:       "manual-lease-test",
		Payload:        []byte("lease-expiry"),
		MaxAttempts:    2,
	})
	if err != nil {
		t.Fatalf("SubmitTask() error = %v", err)
	}
	first, err := service.AcquireTask(ctx, &pb.AcquireTaskRequest{TaskTypes: []string{"manual-lease-test"}, LeaseDuration: durationpb.New(time.Second)})
	if err != nil {
		t.Fatalf("first AcquireTask() error = %v", err)
	}
	if first.GetTask().GetAttempt() != 1 || first.GetTask().GetFencingToken() != 1 {
		t.Fatalf("first lease = %#v, want attempt/token 1", first.GetTask())
	}
	firstLease := &pb.Lease{TaskId: first.GetTask().GetTaskId(), Attempt: first.GetTask().GetAttempt(), FencingToken: first.GetTask().GetFencingToken()}

	var second *pb.AcquireTaskResponse
	for {
		second, err = service.AcquireTask(ctx, &pb.AcquireTaskRequest{TaskTypes: []string{"manual-lease-test"}, LeaseDuration: durationpb.New(5 * time.Second)})
		if err == nil {
			break
		}
		if status.Code(err) != codes.NotFound {
			t.Fatalf("second AcquireTask() error = %v", err)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("task %q was not reassigned before deadline", created.GetTask().GetTaskId())
		case <-time.After(100 * time.Millisecond):
		}
	}
	if second.GetTask().GetAttempt() != 2 || second.GetTask().GetFencingToken() != 2 {
		t.Fatalf("second lease = %#v, want attempt/token 2", second.GetTask())
	}
	if _, err := service.CompleteTask(ctx, &pb.CompleteTaskRequest{Lease: firstLease, Result: []byte("late")}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("late CompleteTask() error = %v, want FailedPrecondition", err)
	}
	secondLease := &pb.Lease{TaskId: second.GetTask().GetTaskId(), Attempt: second.GetTask().GetAttempt(), FencingToken: second.GetTask().GetFencingToken()}
	completed, err := service.CompleteTask(ctx, &pb.CompleteTaskRequest{Lease: secondLease, Result: []byte("current")})
	if err != nil || completed.GetTask().GetState() != string(domain.Succeeded) {
		t.Fatalf("current CompleteTask() response = %#v error = %v, want succeeded", completed, err)
	}
}

func TestComposeOrderFulfillmentIsPersistedWithFencingToken(t *testing.T) {
	service, connection, ctx := composeService(t, 20*time.Second)
	defer connection.Close()
	dsn := os.Getenv(e2eMySQLEnvironment)
	if dsn == "" {
		t.Skipf("set %s to run Compose fulfillment end-to-end tests", e2eMySQLEnvironment)
	}
	orderID := fmt.Sprintf("order-e2e-%d", time.Now().UnixNano())
	fulfillmentRef := fmt.Sprintf("shipment-e2e-%d", time.Now().UnixNano())
	payload, err := json.Marshal(map[string]string{"order_id": orderID, "fulfillment_ref": fulfillmentRef})
	if err != nil {
		t.Fatal(err)
	}
	created, err := service.SubmitTask(ctx, &pb.SubmitTaskRequest{
		IdempotencyKey: fmt.Sprintf("compose-fulfillment-%d", time.Now().UnixNano()),
		TaskType:       "order.fulfill.v1",
		Payload:        payload,
		MaxAttempts:    1,
	})
	if err != nil {
		t.Fatalf("SubmitTask() error = %v", err)
	}
	for {
		task, err := service.GetTask(ctx, &pb.GetTaskRequest{TaskId: created.GetTask().GetTaskId()})
		if err != nil {
			t.Fatalf("GetTask() error = %v", err)
		}
		if task.GetTask().GetState() == string(domain.Succeeded) {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("task %q did not succeed before deadline; last state %q", created.GetTask().GetTaskId(), task.GetTask().GetState())
		case <-time.After(100 * time.Millisecond):
		}
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatalf("open E2E MySQL: %v", err)
	}
	defer db.Close()
	var storedRef string
	var token uint64
	if err := db.QueryRowContext(ctx, `SELECT fulfillment_ref, fencing_token FROM order_fulfillments WHERE order_id = ?`, orderID).Scan(&storedRef, &token); err != nil {
		t.Fatalf("read fulfillment: %v", err)
	}
	if storedRef != fulfillmentRef || token == 0 {
		t.Fatalf("fulfillment = ref %q token %d, want ref %q and positive token", storedRef, token, fulfillmentRef)
	}
}

func TestComposeTaskctlManagesTasksThroughMTLS(t *testing.T) {
	address := os.Getenv(e2eAddressEnvironment)
	certificateDirectory := os.Getenv(e2eCertDirEnvironment)
	if address == "" || certificateDirectory == "" {
		t.Skipf("set %s and %s to run Compose taskctl tests", e2eAddressEnvironment, e2eCertDirEnvironment)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	binary := filepath.Join(t.TempDir(), "taskctl.exe")
	build := exec.CommandContext(ctx, "go", "build", "-o", binary, "../../cmd/taskctl")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build taskctl: %v\n%s", err, output)
	}
	common := []string{
		"--addr", address,
		"--ca-file", filepath.Join(certificateDirectory, "ca.crt"),
		"--cert-file", filepath.Join(certificateDirectory, "worker.crt"),
		"--key-file", filepath.Join(certificateDirectory, "worker.key"),
		"--output", "json",
	}
	created := runTaskctl(t, ctx, binary, append(common, "submit", "--type", "echo", "--idempotency-key", fmt.Sprintf("taskctl-e2e-%d", time.Now().UnixNano()), "--payload", "taskctl-e2e", "--max-attempts", "1")...)
	completed := runTaskctl(t, ctx, binary, append(common, "watch", "--timeout", "20s", "--interval", "100ms", created.TaskID)...)
	if completed.State != string(domain.Succeeded) {
		t.Fatalf("watch state = %q, want Succeeded", completed.State)
	}
	got := runTaskctl(t, ctx, binary, append(common, "get", created.TaskID)...)
	if got.TaskID != created.TaskID || got.State != string(domain.Succeeded) {
		t.Fatalf("get result = %#v, want succeeded task %q", got, created.TaskID)
	}
	pending := runTaskctl(t, ctx, binary, append(common, "submit", "--type", "taskctl-unhandled", "--idempotency-key", fmt.Sprintf("taskctl-cancel-%d", time.Now().UnixNano()), "--payload", "pending", "--max-attempts", "1")...)
	cancelled := runTaskctl(t, ctx, binary, append(common, "cancel", pending.TaskID)...)
	if cancelled.State != string(domain.Cancelled) {
		t.Fatalf("cancel state = %q, want Cancelled", cancelled.State)
	}
}

type taskctlOutput struct {
	TaskID string `json:"task_id"`
	State  string `json:"state"`
}

func runTaskctl(t *testing.T, ctx context.Context, binary string, args ...string) taskctlOutput {
	t.Helper()
	command := exec.CommandContext(ctx, binary, args...)
	output, err := command.Output()
	if err != nil {
		stderr := ""
		if exit, ok := err.(*exec.ExitError); ok {
			stderr = string(exit.Stderr)
		}
		t.Fatalf("taskctl %q: %v\nstderr: %s", args, err, stderr)
	}
	var result taskctlOutput
	if err := json.Unmarshal(output, &result); err != nil {
		t.Fatalf("decode taskctl output %q: %v", output, err)
	}
	if result.TaskID == "" || result.State == "" {
		t.Fatalf("taskctl output = %#v, want task ID and state", result)
	}
	return result
}

func composeService(t *testing.T, timeout time.Duration) (pb.TaskServiceClient, *grpc.ClientConn, context.Context) {
	t.Helper()
	address := os.Getenv(e2eAddressEnvironment)
	certificateDirectory := os.Getenv(e2eCertDirEnvironment)
	if address == "" || certificateDirectory == "" {
		t.Skipf("set %s and %s to run Compose end-to-end tests", e2eAddressEnvironment, e2eCertDirEnvironment)
	}
	tlsConfig, err := loadWorkerTLS(certificateDirectory)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	t.Cleanup(cancel)
	connection, err := grpc.DialContext(ctx, address, grpc.WithBlock(), grpc.WithTransportCredentials(credentials.NewTLS(tlsConfig)))
	if err != nil {
		t.Fatalf("dial coordinator: %v", err)
	}
	return pb.NewTaskServiceClient(connection), connection, ctx
}

func loadWorkerTLS(directory string) (*tls.Config, error) {
	certificate, err := tls.LoadX509KeyPair(filepath.Join(directory, "worker.crt"), filepath.Join(directory, "worker.key"))
	if err != nil {
		return nil, fmt.Errorf("load worker certificate: %w", err)
	}
	caPEM, err := os.ReadFile(filepath.Join(directory, "ca.crt"))
	if err != nil {
		return nil, fmt.Errorf("read CA certificate: %w", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("parse CA certificate")
	}
	return &tls.Config{Certificates: []tls.Certificate{certificate}, RootCAs: roots, ServerName: "localhost", MinVersion: tls.VersionTLS13}, nil
}
