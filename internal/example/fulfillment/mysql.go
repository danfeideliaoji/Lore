package fulfillment

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"task-platform/internal/domain"
)

const fencedUpsert = `
INSERT INTO order_fulfillments
    (order_id, fulfillment_ref, fencing_token, task_id, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
AS incoming
ON DUPLICATE KEY UPDATE
    task_id = IF(order_fulfillments.fulfillment_ref = incoming.fulfillment_ref
                 AND order_fulfillments.fencing_token < incoming.fencing_token,
                 incoming.task_id, order_fulfillments.task_id),
    updated_at = IF(order_fulfillments.fulfillment_ref = incoming.fulfillment_ref
                    AND order_fulfillments.fencing_token < incoming.fencing_token,
                    incoming.updated_at, order_fulfillments.updated_at),
    fencing_token = IF(order_fulfillments.fulfillment_ref = incoming.fulfillment_ref
                       AND order_fulfillments.fencing_token < incoming.fencing_token,
                       incoming.fencing_token, order_fulfillments.fencing_token)`

// MySQLStore persists the fulfillment side effect separately from task state.
type MySQLStore struct {
	db  *sql.DB
	now func() time.Time
}

type fulfillmentRow struct {
	OrderID        string
	FulfillmentRef string
	TaskID         string
	FencingToken   domain.FencingToken
}

// NewMySQLStore constructs a business-side-effect store using the supplied connection pool.
func NewMySQLStore(db *sql.DB) (*MySQLStore, error) {
	if db == nil {
		return nil, ErrInvalidStore
	}
	return &MySQLStore{db: db, now: time.Now}, nil
}

// Apply creates an idempotent fulfillment record or advances its accepted fencing token.
func (s *MySQLStore) Apply(ctx context.Context, command Command) (Outcome, error) {
	if s == nil || s.db == nil || s.now == nil {
		return Outcome{}, ErrInvalidStore
	}
	if err := validateCommand(command); err != nil {
		return Outcome{}, err
	}
	now := s.now().UTC()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Outcome{}, fmt.Errorf("begin fulfillment transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, fencedUpsert, command.OrderID, command.FulfillmentRef, uint64(command.FencingToken), command.TaskID, now, now); err != nil {
		return Outcome{}, fmt.Errorf("upsert fulfillment: %w", err)
	}
	var stored fulfillmentRow
	var token uint64
	if err := tx.QueryRowContext(ctx, `
SELECT order_id, fulfillment_ref, task_id, fencing_token
FROM order_fulfillments
WHERE order_id = ?
FOR UPDATE`, command.OrderID).Scan(&stored.OrderID, &stored.FulfillmentRef, &stored.TaskID, &token); err != nil {
		return Outcome{}, fmt.Errorf("read fulfillment: %w", err)
	}
	stored.FencingToken = domain.FencingToken(token)
	if stored.FulfillmentRef != command.FulfillmentRef {
		return Outcome{}, ErrFulfillmentConflict
	}
	if stored.FencingToken > command.FencingToken {
		return Outcome{}, ErrStaleFencing
	}
	if err := tx.Commit(); err != nil {
		return Outcome{}, fmt.Errorf("commit fulfillment transaction: %w", err)
	}
	return Outcome{OrderID: stored.OrderID, Status: "fulfilled", FencingToken: stored.FencingToken}, nil
}

func validateCommand(command Command) error {
	if strings.TrimSpace(command.OrderID) == "" || len(command.OrderID) > maxOrderIDLength || strings.TrimSpace(command.FulfillmentRef) == "" || len(command.FulfillmentRef) > maxFulfillmentRefLength || len(command.TaskID) != 26 || command.FencingToken == 0 {
		return ErrInvalidCommand
	}
	return nil
}
