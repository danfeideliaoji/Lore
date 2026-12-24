package worker

import (
	"testing"
	"time"

	pb "task-platform/api/taskplatform/v1"
	"task-platform/internal/domain"

	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestTaskFromMessageCopiesLeaseFields(t *testing.T) {
	now := time.Date(2026, time.August, 10, 7, 4, 5, 0, time.UTC)
	expires := now.Add(time.Minute)
	task, err := taskFromMessage(&pb.Task{
		TaskId:         "task-123",
		TaskType:       "email.send",
		State:          string(domain.Running),
		Attempt:        2,
		FencingToken:   3,
		LeaseOwner:     "worker-1",
		UpdatedAt:      timestamppb.New(now),
		LeaseExpiresAt: timestamppb.New(expires),
	})
	if err != nil {
		t.Fatalf("taskFromMessage() error = %v, want nil", err)
	}
	if task.ID != "task-123" || task.Attempt != 2 || task.FencingToken != 3 || task.LeaseOwner == nil || *task.LeaseOwner != "worker-1" {
		t.Fatalf("taskFromMessage() = %#v, want copied lease fields", task)
	}
	if task.LeaseExpiresAt == nil || !task.LeaseExpiresAt.Equal(expires) || !task.UpdatedAt.Equal(now) {
		t.Fatalf("taskFromMessage() timing = %#v, want lease expiry %s and update %s", task, expires, now)
	}
}
