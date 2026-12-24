package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"

	"task-platform/internal/domain"
)

const insertTaskSQL = `INSERT INTO tasks (` + taskColumns + `) VALUES (
	?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
)`

// Submit creates task exactly once per idempotency key. A repeated submission
// with the same logical task returns the original fact-table record.
func (r *Repository) Submit(ctx context.Context, task domain.Task) (SubmitOutcome, error) {
	if len(task.Payload) > r.limits.MaxPayloadBytes {
		return SubmitOutcome{}, fmt.Errorf("payload is %d bytes, limit is %d: %w", len(task.Payload), r.limits.MaxPayloadBytes, ErrPayloadTooLarge)
	}
	row := taskRowFromTask(task)
	persistedTask, err := row.toTask()
	if err != nil {
		return SubmitOutcome{}, fmt.Errorf("prepare task %q for persistence: %w", task.ID, err)
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return SubmitOutcome{}, fmt.Errorf("begin submit transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, insertTaskSQL, row.insertArguments()...); err != nil {
		if isDuplicateKeyError(err) {
			if rollbackErr := tx.Rollback(); rollbackErr != nil {
				return SubmitOutcome{}, fmt.Errorf("rollback duplicate submit transaction: %w", rollbackErr)
			}
			return r.submittedTaskForIdempotencyKey(ctx, task)
		}
		return SubmitOutcome{}, fmt.Errorf("insert task %q: %w", task.ID, err)
	}
	if err := insertAuditEvent(ctx, tx, auditSubmitted, persistedTask, persistedTask.CreatedAt); err != nil {
		return SubmitOutcome{}, err
	}
	if err := tx.Commit(); err != nil {
		return SubmitOutcome{}, fmt.Errorf("commit submit transaction: %w", err)
	}
	return SubmitOutcome{Task: persistedTask, Created: true}, nil
}

func insertAuditEvent(ctx context.Context, tx *sql.Tx, event auditEventType, task domain.Task, occurredAt time.Time) error {
	if _, err := tx.ExecContext(ctx, `
INSERT INTO task_attempts (task_id, event_type, state, attempt, fencing_token, occurred_at)
VALUES (?, ?, ?, ?, ?, ?)`, task.ID, event, task.State, task.Attempt, task.FencingToken, mysqlTime(occurredAt)); err != nil {
		return fmt.Errorf("insert %s audit event for task %q: %w", event, task.ID, err)
	}
	return nil
}

func (r *Repository) submittedTaskForIdempotencyKey(ctx context.Context, submitted domain.Task) (SubmitOutcome, error) {
	var row taskRow
	err := r.db.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM tasks WHERE idempotency_key = ?`, submitted.IdempotencyKey).Scan(row.scanDestinations()...)
	if err != nil {
		return SubmitOutcome{}, fmt.Errorf("read task for idempotency key %q: %w", submitted.IdempotencyKey, err)
	}
	existing, err := row.toTask()
	if err != nil {
		return SubmitOutcome{}, fmt.Errorf("decode task for idempotency key %q: %w", submitted.IdempotencyKey, err)
	}
	if !existing.SameSubmission(domain.Submission{
		TaskType:    submitted.Type,
		Payload:     submitted.Payload,
		MaxAttempts: submitted.MaxAttempts,
	}) {
		return SubmitOutcome{}, fmt.Errorf("idempotency key %q: %w", submitted.IdempotencyKey, ErrIdempotencyConflict)
	}
	return SubmitOutcome{Task: existing}, nil
}

func isDuplicateKeyError(err error) bool {
	var mysqlError *mysqlDriver.MySQLError
	return errors.As(err, &mysqlError) && mysqlError.Number == 1062
}
