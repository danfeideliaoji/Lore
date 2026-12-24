// Package redis implements a rebuildable Redis due-task index.
package redis

import (
	"context"
	"fmt"
	"time"

	redisclient "github.com/redis/go-redis/v9"
)

// Index stores task IDs in a sorted set keyed by their next UTC run time.
type Index struct {
	client  *redisclient.Client
	key     string
	timeout time.Duration
}

// New constructs an index using key as its sole Redis data structure.
func New(client *redisclient.Client, key string, timeout time.Duration) (*Index, error) {
	if client == nil || key == "" || timeout <= 0 {
		return nil, fmt.Errorf("Redis client, key, and operation timeout are required")
	}
	return &Index{client: client, key: key, timeout: timeout}, nil
}

// UpsertDue records taskID at its next run time in UTC milliseconds.
func (i *Index) UpsertDue(ctx context.Context, taskID string, runAt time.Time) error {
	if taskID == "" {
		return fmt.Errorf("invalid Redis due index")
	}
	operationContext, cancel := context.WithTimeout(ctx, i.timeout)
	defer cancel()
	if err := i.client.ZAdd(operationContext, i.key, redisclient.Z{Score: float64(runAt.UTC().UnixMilli()), Member: taskID}).Err(); err != nil {
		return fmt.Errorf("upsert due task %q: %w", taskID, err)
	}
	return nil
}

// Remove deletes taskID when its fact is no longer runnable.
func (i *Index) Remove(ctx context.Context, taskID string) error {
	if taskID == "" {
		return fmt.Errorf("invalid Redis due index")
	}
	operationContext, cancel := context.WithTimeout(ctx, i.timeout)
	defer cancel()
	if err := i.client.ZRem(operationContext, i.key, taskID).Err(); err != nil {
		return fmt.Errorf("remove due task %q: %w", taskID, err)
	}
	return nil
}
