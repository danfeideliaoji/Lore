package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"task-platform/internal/domain"
)

// taskRowQuerier is the narrow dependency required to read one task row from
// either the repository database handle or an existing transaction.
type taskRowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func leaseOwnerArgument(owner *string) any {
	if owner == nil {
		return nil
	}
	return *owner
}

func getTaskByID(ctx context.Context, queryer taskRowQuerier, taskID string) (domain.Task, error) {
	var row taskRow
	err := queryer.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM tasks WHERE task_id = ?`, taskID).Scan(row.scanDestinations()...)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Task{}, fmt.Errorf("task %q: %w", taskID, ErrTaskNotFound)
	}
	if err != nil {
		return domain.Task{}, fmt.Errorf("get task %q: %w", taskID, err)
	}
	task, err := row.toTask()
	if err != nil {
		return domain.Task{}, fmt.Errorf("decode task %q: %w", taskID, err)
	}
	return task, nil
}

// taskRow, taskColumns, and its scan/insert methods are a positional mapping
// contract with the tasks migration. They remain private so persistence shape
// cannot leak into Repository callers.
type taskRow struct {
	taskID         string
	idempotencyKey string
	taskType       string
	payload        []byte
	payloadHash    []byte
	state          string
	attempt        uint64
	fencingToken   uint64
	leaseOwner     sql.NullString
	leaseExpiresAt sql.NullTime
	maxAttempts    uint64
	nextRunAt      sql.NullTime
	result         []byte
	lastError      []byte
	version        uint64
	createdAt      time.Time
	updatedAt      time.Time
	traceParent    sql.NullString
	traceState     sql.NullString
}

func taskRowFromTask(task domain.Task) taskRow {
	row := taskRow{
		taskID:         task.ID,
		idempotencyKey: task.IdempotencyKey,
		taskType:       task.Type,
		payload:        append([]byte{}, task.Payload...),
		payloadHash:    append([]byte(nil), task.PayloadHash[:]...),
		state:          string(task.State),
		attempt:        uint64(task.Attempt),
		fencingToken:   uint64(task.FencingToken),
		maxAttempts:    uint64(task.MaxAttempts),
		result:         append([]byte(nil), task.Result...),
		lastError:      append([]byte(nil), task.LastError...),
		version:        task.Version,
		createdAt:      mysqlTime(task.CreatedAt),
		updatedAt:      mysqlTime(task.UpdatedAt),
		traceParent:    sql.NullString{String: task.TraceParent, Valid: task.TraceParent != ""},
		traceState:     sql.NullString{String: task.TraceState, Valid: task.TraceState != ""},
	}
	if task.LeaseOwner != nil {
		row.leaseOwner = sql.NullString{String: *task.LeaseOwner, Valid: true}
	}
	if task.LeaseExpiresAt != nil {
		row.leaseExpiresAt = sql.NullTime{Time: mysqlTime(*task.LeaseExpiresAt), Valid: true}
	}
	if task.NextRunAt != nil {
		row.nextRunAt = sql.NullTime{Time: mysqlTime(*task.NextRunAt), Valid: true}
	}
	return row
}

func mysqlTime(value time.Time) time.Time {
	return value.UTC().Truncate(time.Microsecond)
}

func (r taskRow) insertArguments() []any {
	return []any{
		r.taskID,
		r.idempotencyKey,
		r.taskType,
		r.payload,
		r.payloadHash,
		r.state,
		r.attempt,
		r.fencingToken,
		r.leaseOwner,
		r.leaseExpiresAt,
		r.maxAttempts,
		r.nextRunAt,
		r.result,
		r.lastError,
		r.version,
		r.createdAt,
		r.updatedAt,
		r.traceParent,
		r.traceState,
	}
}

func (r *taskRow) scanDestinations() []any {
	return []any{
		&r.taskID,
		&r.idempotencyKey,
		&r.taskType,
		&r.payload,
		&r.payloadHash,
		&r.state,
		&r.attempt,
		&r.fencingToken,
		&r.leaseOwner,
		&r.leaseExpiresAt,
		&r.maxAttempts,
		&r.nextRunAt,
		&r.result,
		&r.lastError,
		&r.version,
		&r.createdAt,
		&r.updatedAt,
		&r.traceParent,
		&r.traceState,
	}
}

func (r taskRow) toTask() (domain.Task, error) {
	var payloadHash [32]byte
	if len(r.payloadHash) != len(payloadHash) {
		return domain.Task{}, fmt.Errorf("payload hash has %d bytes, want %d", len(r.payloadHash), len(payloadHash))
	}
	copy(payloadHash[:], r.payloadHash)

	task := domain.Task{
		ID:             r.taskID,
		IdempotencyKey: r.idempotencyKey,
		Type:           r.taskType,
		Payload:        append([]byte(nil), r.payload...),
		PayloadHash:    payloadHash,
		State:          domain.State(r.state),
		Attempt:        domain.Attempt(r.attempt),
		FencingToken:   domain.FencingToken(r.fencingToken),
		MaxAttempts:    domain.Attempt(r.maxAttempts),
		Result:         append([]byte(nil), r.result...),
		LastError:      append([]byte(nil), r.lastError...),
		Version:        r.version,
		CreatedAt:      r.createdAt.UTC(),
		UpdatedAt:      r.updatedAt.UTC(),
	}
	if r.traceParent.Valid {
		task.TraceParent = r.traceParent.String
	}
	if r.traceState.Valid {
		task.TraceState = r.traceState.String
	}
	if r.leaseOwner.Valid {
		leaseOwner := r.leaseOwner.String
		task.LeaseOwner = &leaseOwner
	}
	if r.leaseExpiresAt.Valid {
		leaseExpiresAt := r.leaseExpiresAt.Time.UTC()
		task.LeaseExpiresAt = &leaseExpiresAt
	}
	if r.nextRunAt.Valid {
		nextRunAt := r.nextRunAt.Time.UTC()
		task.NextRunAt = &nextRunAt
	}
	return task, nil
}
