package mysql

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"task-platform/internal/domain"
)

// Complete records the result from a current lease holder. A repeated report
// with the same lease and result returns the previously completed task.
func (r *Repository) Complete(ctx context.Context, lease LeaseRef, taskResult []byte, now time.Time) (domain.Task, error) {
	if !lease.valid() {
		return domain.Task{}, ErrInvalidLeaseRequest
	}
	if len(taskResult) > r.limits.MaxResultBytes {
		return domain.Task{}, fmt.Errorf("result is %d bytes, limit is %d: %w", len(taskResult), r.limits.MaxResultBytes, ErrResultTooLarge)
	}
	now = mysqlTime(now)
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return domain.Task{}, fmt.Errorf("begin complete transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	result, err := tx.ExecContext(ctx, `
		UPDATE tasks
		SET state = ?,
			result = ?,
			lease_owner = NULL,
			lease_expires_at = NULL,
			next_run_at = NULL,
			version = version + 1,
			updated_at = ?
		WHERE task_id = ?
			AND state = ?
			AND attempt = ?
			AND fencing_token = ?
			AND lease_owner = ?
			AND lease_expires_at > ?`,
		domain.Succeeded,
		taskResult,
		now,
		lease.TaskID,
		domain.Running,
		lease.Attempt,
		lease.FencingToken,
		lease.LeaseOwner,
		now,
	)
	if err != nil {
		return domain.Task{}, fmt.Errorf("complete task %q: %w", lease.TaskID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.Task{}, fmt.Errorf("read complete result for task %q: %w", lease.TaskID, err)
	}
	if affected == 1 {
		completed, err := getTaskByID(ctx, tx, lease.TaskID)
		if err != nil {
			return domain.Task{}, err
		}
		if err := insertAuditEvent(ctx, tx, auditSucceeded, completed, now); err != nil {
			return domain.Task{}, err
		}
		if err := tx.Commit(); err != nil {
			return domain.Task{}, fmt.Errorf("commit complete transaction: %w", err)
		}
		return completed, nil
	}

	task, err := getTaskByID(ctx, tx, lease.TaskID)
	if err != nil {
		if errors.Is(err, ErrTaskNotFound) {
			return domain.Task{}, ErrLeaseInvalid
		}
		return domain.Task{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Task{}, fmt.Errorf("commit rejected complete transaction: %w", err)
	}
	if task.State == domain.Succeeded && task.Attempt == lease.Attempt && task.FencingToken == lease.FencingToken {
		if bytes.Equal(task.Result, taskResult) {
			return task, nil
		}
		return domain.Task{}, ErrCompletionConflict
	}
	return domain.Task{}, ErrLeaseInvalid
}

// Fail records a failure from a current lease holder and either schedules a
// retry or marks the task Failed when it cannot be retried.
func (r *Repository) Fail(ctx context.Context, request FailRequest, now time.Time) (domain.Task, error) {
	if !request.Lease.valid() || (request.Retryable && request.NextRunAt == nil) {
		return domain.Task{}, ErrInvalidLeaseRequest
	}
	if len(request.LastError) > r.limits.MaxErrorBytes {
		return domain.Task{}, fmt.Errorf("error is %d bytes, limit is %d: %w", len(request.LastError), r.limits.MaxErrorBytes, ErrErrorTooLarge)
	}
	now = mysqlTime(now)
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return domain.Task{}, fmt.Errorf("begin fail transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if request.Retryable {
		nextRunAt := mysqlTime(*request.NextRunAt)
		result, err := tx.ExecContext(ctx, `
			UPDATE tasks
			SET state = ?,
				last_error = ?,
				lease_owner = NULL,
				lease_expires_at = NULL,
				next_run_at = ?,
				version = version + 1,
				updated_at = ?
			WHERE task_id = ?
				AND state = ?
				AND attempt = ?
				AND fencing_token = ?
				AND lease_owner = ?
				AND lease_expires_at > ?
				AND attempt < max_attempts`,
			domain.RetryWaiting,
			request.LastError,
			nextRunAt,
			now,
			request.Lease.TaskID,
			domain.Running,
			request.Lease.Attempt,
			request.Lease.FencingToken,
			request.Lease.LeaseOwner,
			now,
		)
		if err != nil {
			return domain.Task{}, fmt.Errorf("schedule retry for task %q: %w", request.Lease.TaskID, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return domain.Task{}, fmt.Errorf("read retry result for task %q: %w", request.Lease.TaskID, err)
		}
		if affected == 1 {
			return r.failedTaskFromTransaction(ctx, tx, request.Lease.TaskID, "retry", auditRetryWaiting, now)
		}
	}

	result, err := tx.ExecContext(ctx, `
		UPDATE tasks
		SET state = ?,
			last_error = ?,
			lease_owner = NULL,
			lease_expires_at = NULL,
			next_run_at = NULL,
			version = version + 1,
			updated_at = ?
		WHERE task_id = ?
			AND state = ?
			AND attempt = ?
			AND fencing_token = ?
			AND lease_owner = ?
			AND lease_expires_at > ?`,
		domain.Failed,
		request.LastError,
		now,
		request.Lease.TaskID,
		domain.Running,
		request.Lease.Attempt,
		request.Lease.FencingToken,
		request.Lease.LeaseOwner,
		now,
	)
	if err != nil {
		return domain.Task{}, fmt.Errorf("fail task %q: %w", request.Lease.TaskID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.Task{}, fmt.Errorf("read fail result for task %q: %w", request.Lease.TaskID, err)
	}
	if affected == 1 {
		return r.failedTaskFromTransaction(ctx, tx, request.Lease.TaskID, "final", auditFailed, now)
	}
	task, err := getTaskByID(ctx, tx, request.Lease.TaskID)
	if err != nil {
		if errors.Is(err, ErrTaskNotFound) {
			return domain.Task{}, ErrLeaseInvalid
		}
		return domain.Task{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Task{}, fmt.Errorf("commit rejected fail transaction: %w", err)
	}
	if task.Attempt == request.Lease.Attempt && task.FencingToken == request.Lease.FencingToken && bytes.Equal(task.LastError, request.LastError) {
		if task.State == domain.Failed || (task.State == domain.RetryWaiting && request.Retryable) {
			return task, nil
		}
	}
	if task.Attempt == request.Lease.Attempt && task.FencingToken == request.Lease.FencingToken && (task.State == domain.Failed || task.State == domain.RetryWaiting) {
		return domain.Task{}, ErrFailureConflict
	}
	return domain.Task{}, ErrLeaseInvalid
}

// Cancel transitions a non-terminal task to Cancelled. If the task is already
// terminal, it returns the existing terminal record unchanged.
func (r *Repository) Cancel(ctx context.Context, taskID string, now time.Time) (domain.Task, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return domain.Task{}, fmt.Errorf("begin cancel transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	result, err := tx.ExecContext(ctx, `
		UPDATE tasks
		SET state = ?,
			lease_owner = NULL,
			lease_expires_at = NULL,
			next_run_at = NULL,
			version = version + 1,
			updated_at = ?
		WHERE task_id = ?
			AND state IN (?, ?, ?)`,
		domain.Cancelled,
		now.UTC(),
		taskID,
		domain.Pending,
		domain.Running,
		domain.RetryWaiting,
	)
	if err != nil {
		return domain.Task{}, fmt.Errorf("cancel task %q: %w", taskID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.Task{}, fmt.Errorf("read cancel result for task %q: %w", taskID, err)
	}
	task, err := getTaskByID(ctx, tx, taskID)
	if err != nil {
		return domain.Task{}, err
	}
	if affected == 1 {
		if err := insertAuditEvent(ctx, tx, auditCancelled, task, mysqlTime(now)); err != nil {
			return domain.Task{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.Task{}, fmt.Errorf("commit cancel transaction: %w", err)
	}
	return task, nil
}
