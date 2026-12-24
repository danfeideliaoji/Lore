package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"task-platform/internal/domain"
)

// Acquire atomically leases one due task supported by request.
func (r *Repository) Acquire(ctx context.Context, request AcquireRequest, now time.Time) (domain.Task, error) {
	if err := request.validate(); err != nil {
		return domain.Task{}, err
	}
	now = mysqlTime(now)
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return domain.Task{}, fmt.Errorf("begin acquire transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	placeholders := strings.TrimRight(strings.Repeat("?,", len(request.TaskTypes)), ",")
	args := make([]any, 0, len(request.TaskTypes)+3)
	for _, taskType := range request.TaskTypes {
		args = append(args, taskType)
	}
	args = append(args, domain.Pending, domain.RetryWaiting, now)

	var taskID string
	err = tx.QueryRowContext(ctx, `
		SELECT task_id
		FROM tasks
		WHERE task_type IN (`+placeholders+`)
			AND state IN (?, ?)
			AND next_run_at <= ?
			AND attempt < max_attempts
		ORDER BY next_run_at, task_id
		LIMIT 1
		FOR UPDATE SKIP LOCKED`, args...).Scan(&taskID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Task{}, ErrNoTaskAvailable
	}
	if err != nil {
		return domain.Task{}, fmt.Errorf("select task to acquire: %w", err)
	}

	task, err := getTaskByID(ctx, tx, taskID)
	if err != nil {
		return domain.Task{}, err
	}
	nextAttempt, err := task.Attempt.Next()
	if err != nil {
		return domain.Task{}, err
	}
	nextToken, err := task.FencingToken.Next()
	if err != nil {
		return domain.Task{}, err
	}
	leaseExpiresAt := mysqlTime(now.Add(request.LeaseDuration))
	result, err := tx.ExecContext(ctx, `
		UPDATE tasks
		SET state = ?,
			attempt = ?,
			fencing_token = ?,
			lease_owner = ?,
			lease_expires_at = ?,
			next_run_at = NULL,
			version = version + 1,
			updated_at = ?
		WHERE task_id = ?
			AND state IN (?, ?)
			AND next_run_at <= ?
			AND attempt = ?
			AND fencing_token = ?`,
		domain.Running,
		nextAttempt,
		nextToken,
		request.LeaseOwner,
		leaseExpiresAt,
		now,
		task.ID,
		domain.Pending,
		domain.RetryWaiting,
		now,
		task.Attempt,
		task.FencingToken,
	)
	if err != nil {
		return domain.Task{}, fmt.Errorf("acquire task %q: %w", taskID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.Task{}, fmt.Errorf("read acquire result for task %q: %w", taskID, err)
	}
	if affected != 1 {
		return domain.Task{}, ErrNoTaskAvailable
	}
	acquired, err := getTaskByID(ctx, tx, taskID)
	if err != nil {
		return domain.Task{}, err
	}
	if err := insertAuditEvent(ctx, tx, auditAcquired, acquired, now); err != nil {
		return domain.Task{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Task{}, fmt.Errorf("commit acquire transaction: %w", err)
	}
	return acquired, nil
}

// Renew extends a current, still-valid lease without changing its attempt or token.
func (r *Repository) Renew(ctx context.Context, lease LeaseRef, duration time.Duration, now time.Time) (domain.Task, error) {
	if !lease.valid() || duration <= 0 {
		return domain.Task{}, ErrInvalidLeaseRequest
	}
	now = mysqlTime(now)
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return domain.Task{}, fmt.Errorf("begin renew transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	expiresAt := mysqlTime(now.Add(duration))
	result, err := tx.ExecContext(ctx, `
		UPDATE tasks
		SET lease_expires_at = ?, version = version + 1, updated_at = ?
		WHERE task_id = ?
			AND state = ?
			AND attempt = ?
			AND fencing_token = ?
			AND lease_owner = ?
			AND lease_expires_at > ?`,
		expiresAt,
		now,
		lease.TaskID,
		domain.Running,
		lease.Attempt,
		lease.FencingToken,
		lease.LeaseOwner,
		now,
	)
	if err != nil {
		return domain.Task{}, fmt.Errorf("renew task %q: %w", lease.TaskID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return domain.Task{}, fmt.Errorf("read renew result for task %q: %w", lease.TaskID, err)
	}
	if affected == 0 {
		if _, err := getTaskByID(ctx, tx, lease.TaskID); err != nil && !errors.Is(err, ErrTaskNotFound) {
			return domain.Task{}, err
		}
		if err := tx.Commit(); err != nil {
			return domain.Task{}, fmt.Errorf("commit rejected renew transaction: %w", err)
		}
		return domain.Task{}, ErrLeaseInvalid
	}
	renewed, err := getTaskByID(ctx, tx, lease.TaskID)
	if err != nil {
		return domain.Task{}, err
	}
	if err := insertAuditEvent(ctx, tx, auditRenewed, renewed, now); err != nil {
		return domain.Task{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Task{}, fmt.Errorf("commit renew transaction: %w", err)
	}
	return renewed, nil
}

// ExpireLeases transitions up to limit expired running tasks to RetryWaiting
// or Failed. It does not start a background loop; callers choose when to run
// this bounded recovery operation.
func (r *Repository) ExpireLeases(ctx context.Context, now time.Time, policy domain.RetryPolicy, jitter domain.Jitter, limit int) (int, error) {
	if limit <= 0 {
		return 0, ErrInvalidExpiryLimit
	}
	now = mysqlTime(now)
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return 0, fmt.Errorf("begin expire leases transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(ctx, `
		SELECT task_id
		FROM tasks
		WHERE state = ? AND lease_expires_at <= ?
		ORDER BY lease_expires_at, task_id
		LIMIT ?
		FOR UPDATE SKIP LOCKED`, domain.Running, now, limit)
	if err != nil {
		return 0, fmt.Errorf("select expired leases: %w", err)
	}
	var taskIDs []string
	for rows.Next() {
		var taskID string
		if err := rows.Scan(&taskID); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("scan expired lease: %w", err)
		}
		taskIDs = append(taskIDs, taskID)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("iterate expired leases: %w", err)
	}
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("close expired lease rows: %w", err)
	}

	processed := 0
	for _, taskID := range taskIDs {
		task, err := getTaskByID(ctx, tx, taskID)
		if err != nil {
			return 0, err
		}
		if task.LeaseExpiresAt == nil {
			continue
		}

		state := domain.Failed
		var nextRunAt any
		if task.Attempt < task.MaxAttempts {
			delay, err := policy.DelayAfterFailure(task.Attempt, jitter)
			if err != nil {
				return 0, fmt.Errorf("compute retry delay for task %q: %w", task.ID, err)
			}
			state = domain.RetryWaiting
			nextRunAt = mysqlTime(now.Add(delay))
		}

		diagnostic := []byte("lease expired")
		if len(diagnostic) > r.limits.MaxErrorBytes {
			diagnostic = diagnostic[:r.limits.MaxErrorBytes]
		}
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
				AND lease_owner <=> ?
				AND lease_expires_at = ?
				AND lease_expires_at <= ?`,
			state,
			diagnostic,
			nextRunAt,
			now,
			task.ID,
			domain.Running,
			task.Attempt,
			task.FencingToken,
			leaseOwnerArgument(task.LeaseOwner),
			mysqlTime(*task.LeaseExpiresAt),
			now,
		)
		if err != nil {
			return 0, fmt.Errorf("expire lease for task %q: %w", task.ID, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return 0, fmt.Errorf("read expiry result for task %q: %w", task.ID, err)
		}
		processed += int(affected)
		if affected == 1 {
			expired, err := getTaskByID(ctx, tx, task.ID)
			if err != nil {
				return 0, err
			}
			if err := insertAuditEvent(ctx, tx, auditLeaseExpired, expired, now); err != nil {
				return 0, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit expire leases transaction: %w", err)
	}
	return processed, nil
}

func (r *Repository) failedTaskFromTransaction(ctx context.Context, tx *sql.Tx, taskID, outcome string, event auditEventType, now time.Time) (domain.Task, error) {
	task, err := getTaskByID(ctx, tx, taskID)
	if err != nil {
		return domain.Task{}, err
	}
	if err := insertAuditEvent(ctx, tx, event, task, now); err != nil {
		return domain.Task{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.Task{}, fmt.Errorf("commit %s failure transaction: %w", outcome, err)
	}
	return task, nil
}
