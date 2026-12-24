// Package mysql persists task state in MySQL, the platform's source of truth.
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

var (
	ErrTaskNotFound         = errors.New("task not found")
	ErrInvalidLimits        = errors.New("invalid repository size limits")
	ErrPayloadTooLarge      = errors.New("task payload exceeds configured limit")
	ErrIdempotencyConflict  = errors.New("idempotency key conflicts with a different task")
	ErrInvalidLeaseRequest  = errors.New("invalid lease request")
	ErrNoTaskAvailable      = errors.New("no task available")
	ErrLeaseInvalid         = errors.New("lease is invalid or expired")
	ErrCompletionConflict   = errors.New("completion conflicts with existing task result")
	ErrFailureConflict      = errors.New("failure conflicts with existing task error")
	ErrResultTooLarge       = errors.New("task result exceeds configured limit")
	ErrErrorTooLarge        = errors.New("task error exceeds configured limit")
	ErrInvalidExpiryLimit   = errors.New("invalid lease expiry scan limit")
	ErrInvalidRecoveryLimit = errors.New("invalid recovery scan limit")
)

// Limits bounds task data accepted by the repository. Payload, result, and
// error limits are each enforced before the corresponding task data is written.
type Limits struct {
	MaxPayloadBytes int
	MaxResultBytes  int
	MaxErrorBytes   int
}

// LeaseRef identifies one running task lease and its fencing token.
type LeaseRef struct {
	TaskID       string
	Attempt      domain.Attempt
	FencingToken domain.FencingToken
	LeaseOwner   string
}

// AcquireRequest specifies which task may be leased by an owner.
type AcquireRequest struct {
	TaskTypes     []string
	LeaseOwner    string
	LeaseDuration time.Duration
}

// FailRequest describes a failure reported by a current lease holder.
type FailRequest struct {
	Lease     LeaseRef
	Retryable bool
	LastError []byte
	NextRunAt *time.Time
}

// RecoveryCursor identifies a stable position in the recoverable-task index.
type RecoveryCursor struct {
	NextRunAt time.Time
	TaskID    string
}

type auditEventType string

const (
	auditSubmitted    auditEventType = "Submitted"
	auditAcquired     auditEventType = "Acquired"
	auditRenewed      auditEventType = "Renewed"
	auditSucceeded    auditEventType = "Succeeded"
	auditRetryWaiting auditEventType = "RetryWaiting"
	auditFailed       auditEventType = "Failed"
	auditCancelled    auditEventType = "Cancelled"
	auditLeaseExpired auditEventType = "LeaseExpired"
)

func (r AcquireRequest) validate() error {
	if len(r.TaskTypes) == 0 || strings.TrimSpace(r.LeaseOwner) == "" || r.LeaseDuration <= 0 {
		return ErrInvalidLeaseRequest
	}
	for _, taskType := range r.TaskTypes {
		if strings.TrimSpace(taskType) == "" {
			return ErrInvalidLeaseRequest
		}
	}
	return nil
}

const taskColumns = `
	task_id,
	idempotency_key,
	task_type,
	payload,
	payload_hash,
	state,
	attempt,
	fencing_token,
	lease_owner,
	lease_expires_at,
	max_attempts,
	next_run_at,
	result,
	last_error,
	version,
	created_at,
	updated_at,
	trace_parent,
	trace_state`

// Repository provides context-aware access to the tasks fact table.
// The caller owns the supplied database handle and its lifecycle.
type Repository struct {
	db     *sql.DB
	limits Limits
}

// SubmitOutcome reports whether Submit created a new logical task.
type SubmitOutcome struct {
	Task    domain.Task
	Created bool
}

// NewRepository creates a repository that uses db and enforces limits.
func NewRepository(db *sql.DB, limits Limits) (*Repository, error) {
	if limits.MaxPayloadBytes <= 0 || limits.MaxResultBytes <= 0 || limits.MaxErrorBytes <= 0 {
		return nil, fmt.Errorf("payload %d, result %d, error %d: %w", limits.MaxPayloadBytes, limits.MaxResultBytes, limits.MaxErrorBytes, ErrInvalidLimits)
	}
	return &Repository{db: db, limits: limits}, nil
}

// valid rejects malformed lease identity before any conditional state write.
func (lease LeaseRef) valid() bool {
	return lease.TaskID != "" && strings.TrimSpace(lease.LeaseOwner) != ""
}

// Ping verifies that the database can be reached before the repository is used.
func (r *Repository) Ping(ctx context.Context) error {
	if err := r.db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping MySQL: %w", err)
	}
	return nil
}

// Get returns the current fact-table record for taskID.
func (r *Repository) Get(ctx context.Context, taskID string) (domain.Task, error) {
	return getTaskByID(ctx, r.db, taskID)
}

// StateCounts reads current authoritative task counts grouped by state.
func (r *Repository) StateCounts(ctx context.Context) (map[domain.State]uint64, error) {
	counts := map[domain.State]uint64{
		domain.Pending:      0,
		domain.Running:      0,
		domain.RetryWaiting: 0,
		domain.Succeeded:    0,
		domain.Failed:       0,
		domain.Cancelled:    0,
	}
	rows, err := r.db.QueryContext(ctx, `SELECT state, COUNT(*) FROM tasks GROUP BY state`)
	if err != nil {
		return nil, fmt.Errorf("query task state counts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var state domain.State
		var count uint64
		if err := rows.Scan(&state, &count); err != nil {
			return nil, fmt.Errorf("scan task state count: %w", err)
		}
		if _, ok := counts[state]; !ok {
			return nil, fmt.Errorf("unexpected persisted task state %q", state)
		}
		counts[state] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate task state counts: %w", err)
	}
	return counts, nil
}

// RecoverablePage reads one bounded page of MySQL task facts required to
// rebuild a schedule index. It deliberately does not mutate task state.
func (r *Repository) RecoverablePage(ctx context.Context, cursor *RecoveryCursor, limit int) ([]domain.Task, *RecoveryCursor, error) {
	if limit <= 0 {
		return nil, nil, ErrInvalidRecoveryLimit
	}
	query := `SELECT ` + taskColumns + `
		FROM tasks
		WHERE state IN (?, ?) AND next_run_at IS NOT NULL`
	args := []any{domain.Pending, domain.RetryWaiting}
	if cursor != nil {
		nextRunAt := mysqlTime(cursor.NextRunAt)
		query += ` AND (next_run_at > ? OR (next_run_at = ? AND task_id > ?))`
		args = append(args, nextRunAt, nextRunAt, cursor.TaskID)
	}
	query += ` ORDER BY next_run_at, task_id LIMIT ?`
	args = append(args, limit)

	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("query recoverable task page: %w", err)
	}
	defer rows.Close()

	tasks := make([]domain.Task, 0, limit)
	for rows.Next() {
		var row taskRow
		if err := rows.Scan(row.scanDestinations()...); err != nil {
			return nil, nil, fmt.Errorf("scan recoverable task: %w", err)
		}
		task, err := row.toTask()
		if err != nil {
			return nil, nil, fmt.Errorf("decode recoverable task %q: %w", row.taskID, err)
		}
		tasks = append(tasks, task)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate recoverable tasks: %w", err)
	}
	if len(tasks) == 0 {
		return tasks, nil, nil
	}
	last := tasks[len(tasks)-1]
	if last.NextRunAt == nil {
		return nil, nil, fmt.Errorf("recoverable task %q has no next run time", last.ID)
	}
	return tasks, &RecoveryCursor{NextRunAt: *last.NextRunAt, TaskID: last.ID}, nil
}
