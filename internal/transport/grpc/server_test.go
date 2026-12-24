package grpc

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"sync"
	"testing"
	"time"

	pb "task-platform/api/taskplatform/v1"
	"task-platform/internal/coordinator"
	"task-platform/internal/domain"
	"task-platform/internal/observability"
	storage "task-platform/internal/storage/mysql"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
)

func TestConcurrentUnaryInterceptorRejectsWhenFull(t *testing.T) {
	interceptor, err := ConcurrentUnaryInterceptor(1)
	if err != nil {
		t.Fatalf("ConcurrentUnaryInterceptor() error = %v, want nil", err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	var wait sync.WaitGroup
	wait.Add(1)
	go func() {
		defer wait.Done()
		_, _ = interceptor(t.Context(), nil, nil, func(context.Context, any) (any, error) {
			close(started)
			<-release
			return nil, nil
		})
	}()
	<-started

	_, err = interceptor(t.Context(), nil, nil, func(context.Context, any) (any, error) { return nil, nil })
	if got, want := status.Code(err), codes.ResourceExhausted; got != want {
		t.Fatalf("interceptor error status = %s, want %s (error %v)", got, want, err)
	}
	close(release)
	wait.Wait()
}

func TestServerSubmitMapsRequestAndDomainError(t *testing.T) {
	t.Run("returns persisted task", func(t *testing.T) {
		createdAt := time.Date(2026, time.August, 9, 7, 4, 5, 0, time.UTC)
		useCase := &submitterStub{outcome: storage.SubmitOutcome{
			Task: domain.Task{
				ID:             "task-123",
				IdempotencyKey: "request-123",
				Type:           "email.send",
				Payload:        []byte("hello"),
				State:          domain.Pending,
				MaxAttempts:    3,
				CreatedAt:      createdAt,
				UpdatedAt:      createdAt,
			},
			Created: true,
		}}
		server := NewServer(useCase)

		got, err := server.SubmitTask(t.Context(), &pb.SubmitTaskRequest{
			IdempotencyKey: "request-123",
			TaskType:       "email.send",
			Payload:        []byte("hello"),
			MaxAttempts:    3,
		})
		if err != nil {
			t.Fatalf("SubmitTask() error = %v, want nil", err)
		}
		if useCase.input.IdempotencyKey != "request-123" || useCase.input.TaskType != "email.send" || string(useCase.input.Payload) != "hello" || useCase.input.MaxAttempts != 3 {
			t.Fatalf("Submit() input = %#v, want mapped request", useCase.input)
		}
		if !got.Created || got.Task.GetTaskId() != "task-123" || got.Task.GetState() != string(domain.Pending) {
			t.Fatalf("SubmitTask() response = %#v, want persisted pending task", got)
		}
	})

	t.Run("maps invalid submission", func(t *testing.T) {
		server := NewServer(&submitterStub{err: domain.ErrInvalidSubmission})

		_, err := server.SubmitTask(t.Context(), &pb.SubmitTaskRequest{})
		if got, want := status.Code(err), codes.InvalidArgument; got != want {
			t.Fatalf("SubmitTask() status = %s, want %s (error %v)", got, want, err)
		}
	})
}

func TestServerSubmitPersistsIncomingTraceContext(t *testing.T) {
	shutdown, err := observability.ConfigureTracing(t.Context(), "test", "")
	if err != nil {
		t.Fatalf("ConfigureTracing() error = %v", err)
	}
	t.Cleanup(func() { _ = shutdown(t.Context()) })

	useCase := &submitterStub{outcome: storage.SubmitOutcome{Task: domain.Task{ID: "task-123"}}}
	server := NewServer(useCase)
	ctx := metadata.NewIncomingContext(t.Context(), metadata.Pairs(
		"traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
		"tracestate", "vendor=value",
	))

	_, err = server.SubmitTask(ctx, &pb.SubmitTaskRequest{
		IdempotencyKey: "request-123",
		TaskType:       "email.send",
		MaxAttempts:    1,
	})
	if err != nil {
		t.Fatalf("SubmitTask() error = %v, want nil", err)
	}
	if useCase.input.TraceParent != "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01" || useCase.input.TraceState != "vendor=value" {
		t.Fatalf("Submit() trace context = (%q, %q), want incoming W3C headers", useCase.input.TraceParent, useCase.input.TraceState)
	}
}

func TestServerAcquireDerivesLeaseOwnerFromClientCertificate(t *testing.T) {
	t.Run("uses client certificate common name", func(t *testing.T) {
		useCase := &acquireStub{}
		server := NewServer(useCase)
		ctx := peer.NewContext(t.Context(), &peer.Peer{AuthInfo: credentials.TLSInfo{State: tls.ConnectionState{
			PeerCertificates: []*x509.Certificate{{Subject: pkix.Name{CommonName: "worker-1"}}},
		}}})

		got, err := server.AcquireTask(ctx, &pb.AcquireTaskRequest{
			TaskTypes:     []string{"email.send"},
			LeaseDuration: durationpb.New(time.Minute),
		})
		if err != nil {
			t.Fatalf("AcquireTask() error = %v, want nil", err)
		}
		if useCase.request.LeaseOwner != "worker-1" || useCase.request.LeaseDuration != time.Minute {
			t.Fatalf("Acquire() request = %#v, want certificate-bound owner and duration", useCase.request)
		}
		if got.GetTask().GetTaskId() != "task-123" {
			t.Fatalf("AcquireTask() response = %#v, want acquired task", got)
		}
	})

	t.Run("rejects missing peer identity", func(t *testing.T) {
		server := NewServer(&acquireStub{})
		_, err := server.AcquireTask(t.Context(), &pb.AcquireTaskRequest{LeaseDuration: durationpb.New(time.Minute)})
		if got, want := status.Code(err), codes.Unauthenticated; got != want {
			t.Fatalf("AcquireTask() status = %s, want %s (error %v)", got, want, err)
		}
	})
}

func TestServerCompleteBindsLeaseToClientCertificate(t *testing.T) {
	useCase := &completeStub{}
	server := NewServer(useCase)
	ctx := peer.NewContext(t.Context(), &peer.Peer{AuthInfo: credentials.TLSInfo{State: tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{{Subject: pkix.Name{CommonName: "worker-1"}}},
	}}})

	got, err := server.CompleteTask(ctx, &pb.CompleteTaskRequest{
		Lease:  &pb.Lease{TaskId: "task-123", Attempt: 2, FencingToken: 3},
		Result: []byte("done"),
	})
	if err != nil {
		t.Fatalf("CompleteTask() error = %v, want nil", err)
	}
	wantLease := storage.LeaseRef{TaskID: "task-123", Attempt: 2, FencingToken: 3, LeaseOwner: "worker-1"}
	if useCase.lease != wantLease || string(useCase.result) != "done" {
		t.Fatalf("Complete() input = lease %#v result %q, want %#v and %q", useCase.lease, useCase.result, wantLease, "done")
	}
	if got.GetTask().GetTaskId() != "task-123" {
		t.Fatalf("CompleteTask() response = %#v, want completed task", got)
	}
}

func TestServerFailBindsLeaseToClientCertificate(t *testing.T) {
	useCase := &failStub{}
	server := NewServer(useCase)
	ctx := peer.NewContext(t.Context(), &peer.Peer{AuthInfo: credentials.TLSInfo{State: tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{{Subject: pkix.Name{CommonName: "worker-1"}}},
	}}})

	got, err := server.FailTask(ctx, &pb.FailTaskRequest{
		Lease:     &pb.Lease{TaskId: "task-123", Attempt: 2, FencingToken: 3},
		Retryable: true,
		LastError: []byte("temporary"),
	})
	if err != nil {
		t.Fatalf("FailTask() error = %v, want nil", err)
	}
	wantLease := storage.LeaseRef{TaskID: "task-123", Attempt: 2, FencingToken: 3, LeaseOwner: "worker-1"}
	if useCase.input.Lease != wantLease || !useCase.input.Retryable || string(useCase.input.LastError) != "temporary" {
		t.Fatalf("Fail() input = %#v, want certificate-bound retryable failure", useCase.input)
	}
	if got.GetTask().GetTaskId() != "task-123" {
		t.Fatalf("FailTask() response = %#v, want failed task", got)
	}
}

func TestServerFailMapsDuplicateFailureToAlreadyExists(t *testing.T) {
	useCase := &failStub{err: storage.ErrFailureConflict}
	server := NewServer(useCase)
	ctx := peer.NewContext(t.Context(), &peer.Peer{AuthInfo: credentials.TLSInfo{State: tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{{Subject: pkix.Name{CommonName: "worker-1"}}},
	}}})

	_, err := server.FailTask(ctx, &pb.FailTaskRequest{Lease: &pb.Lease{TaskId: "task-123", Attempt: 1, FencingToken: 1}, LastError: []byte("temporary")})
	if got, want := status.Code(err), codes.AlreadyExists; got != want {
		t.Fatalf("FailTask() status = %s, want %s (error %v)", got, want, err)
	}
}

func TestServerRenewBindsLeaseToClientCertificate(t *testing.T) {
	useCase := &renewStub{}
	server := NewServer(useCase)
	ctx := peer.NewContext(t.Context(), &peer.Peer{AuthInfo: credentials.TLSInfo{State: tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{{Subject: pkix.Name{CommonName: "worker-1"}}},
	}}})

	got, err := server.RenewLease(ctx, &pb.RenewLeaseRequest{
		Lease:         &pb.Lease{TaskId: "task-123", Attempt: 2, FencingToken: 3},
		LeaseDuration: durationpb.New(time.Minute),
	})
	if err != nil {
		t.Fatalf("RenewLease() error = %v, want nil", err)
	}
	wantLease := storage.LeaseRef{TaskID: "task-123", Attempt: 2, FencingToken: 3, LeaseOwner: "worker-1"}
	if useCase.lease != wantLease || useCase.duration != time.Minute {
		t.Fatalf("Renew() input = lease %#v duration %s, want %#v and %s", useCase.lease, useCase.duration, wantLease, time.Minute)
	}
	if got.GetTask().GetTaskId() != "task-123" {
		t.Fatalf("RenewLease() response = %#v, want renewed task", got)
	}
}

func TestServerGetReturnsCurrentTask(t *testing.T) {
	useCase := &getStub{}
	server := NewServer(useCase)

	got, err := server.GetTask(t.Context(), &pb.GetTaskRequest{TaskId: "task-123"})
	if err != nil {
		t.Fatalf("GetTask() error = %v, want nil", err)
	}
	if useCase.taskID != "task-123" || got.GetTask().GetTaskId() != "task-123" {
		t.Fatalf("GetTask() response = %#v, use case task ID = %q, want task-123", got, useCase.taskID)
	}
}

func TestServerCancelReturnsCurrentTask(t *testing.T) {
	useCase := &cancelStub{}
	server := NewServer(useCase)

	got, err := server.CancelTask(t.Context(), &pb.CancelTaskRequest{TaskId: "task-123"})
	if err != nil {
		t.Fatalf("CancelTask() error = %v, want nil", err)
	}
	if useCase.taskID != "task-123" || got.GetTask().GetTaskId() != "task-123" {
		t.Fatalf("CancelTask() response = %#v, use case task ID = %q, want task-123", got, useCase.taskID)
	}
}

type submitterStub struct {
	input   coordinator.SubmitInput
	outcome storage.SubmitOutcome
	err     error
}

func (s *submitterStub) Submit(_ context.Context, input coordinator.SubmitInput) (storage.SubmitOutcome, error) {
	s.input = input
	if s.err != nil {
		return storage.SubmitOutcome{}, s.err
	}
	return s.outcome, nil
}

func (s *submitterStub) Acquire(_ context.Context, _ storage.AcquireRequest) (domain.Task, error) {
	return domain.Task{}, nil
}

func (s *submitterStub) Get(_ context.Context, taskID string) (domain.Task, error) {
	return domain.Task{ID: taskID}, nil
}

func (s *submitterStub) Cancel(_ context.Context, taskID string) (domain.Task, error) {
	return domain.Task{ID: taskID}, nil
}

func (s *submitterStub) Renew(_ context.Context, _ storage.LeaseRef, _ time.Duration) (domain.Task, error) {
	return domain.Task{}, nil
}

type renewStub struct {
	submitterStub
	lease    storage.LeaseRef
	duration time.Duration
}

func (s *renewStub) Renew(_ context.Context, lease storage.LeaseRef, duration time.Duration) (domain.Task, error) {
	s.lease = lease
	s.duration = duration
	return domain.Task{ID: lease.TaskID}, nil
}

type cancelStub struct {
	submitterStub
	taskID string
}

func (s *cancelStub) Cancel(_ context.Context, taskID string) (domain.Task, error) {
	s.taskID = taskID
	return domain.Task{ID: taskID}, nil
}

func (s *submitterStub) Complete(_ context.Context, _ coordinator.CompleteInput) (domain.Task, error) {
	return domain.Task{}, nil
}

func (s *submitterStub) Fail(_ context.Context, _ coordinator.FailInput) (domain.Task, error) {
	return domain.Task{}, nil
}

type acquireStub struct {
	submitterStub
	request storage.AcquireRequest
}

func (s *acquireStub) Acquire(_ context.Context, request storage.AcquireRequest) (domain.Task, error) {
	s.request = request
	return domain.Task{ID: "task-123"}, nil
}

type completeStub struct {
	submitterStub
	lease  storage.LeaseRef
	result []byte
}

func (s *completeStub) Complete(_ context.Context, input coordinator.CompleteInput) (domain.Task, error) {
	s.lease = input.Lease
	s.result = append([]byte(nil), input.Result...)
	return domain.Task{ID: input.Lease.TaskID}, nil
}

type failStub struct {
	submitterStub
	input coordinator.FailInput
	err   error
}

type getStub struct {
	submitterStub
	taskID string
}

func (s *getStub) Get(_ context.Context, taskID string) (domain.Task, error) {
	s.taskID = taskID
	return domain.Task{ID: taskID}, nil
}

func (s *failStub) Fail(_ context.Context, input coordinator.FailInput) (domain.Task, error) {
	s.input = input
	if s.err != nil {
		return domain.Task{}, s.err
	}
	return domain.Task{ID: input.Lease.TaskID}, nil
}
