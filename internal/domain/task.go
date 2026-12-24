// Package domain contains task scheduling domain primitives.
package domain

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"time"
)

var (
	// ErrInvalidTransition indicates that a task state transition is not permitted.
	ErrInvalidTransition = errors.New("invalid task state transition")
	// ErrCounterOverflow indicates that a task-local counter cannot be incremented.
	ErrCounterOverflow = errors.New("task counter overflow")
	// ErrInvalidSubmission indicates that immutable task submission fields are invalid.
	ErrInvalidSubmission = errors.New("invalid task submission")
)

// State is a task's lifecycle state.
type State string

const (
	Pending      State = "Pending"
	Running      State = "Running"
	RetryWaiting State = "RetryWaiting"
	Succeeded    State = "Succeeded"
	Failed       State = "Failed"
	Cancelled    State = "Cancelled"
)

// Attempt is the number of times a task has been assigned for execution.
type Attempt uint64

// FencingToken identifies the current lease holder for a task attempt.
type FencingToken uint64

// Task is the domain representation of a scheduled task.
type Task struct {
	ID             string
	IdempotencyKey string
	Type           string
	Payload        []byte
	PayloadHash    [sha256.Size]byte
	State          State
	Attempt        Attempt
	FencingToken   FencingToken
	LeaseOwner     *string
	LeaseExpiresAt *time.Time
	MaxAttempts    Attempt
	NextRunAt      *time.Time
	Result         []byte
	LastError      []byte
	Version        uint64
	CreatedAt      time.Time
	UpdatedAt      time.Time
	TraceParent    string
	TraceState     string
}

// Submission contains the immutable comparison tuple for a logical task.
type Submission struct {
	TaskID         string
	IdempotencyKey string
	TaskType       string
	Payload        []byte
	MaxAttempts    Attempt
}

// NewTaskFromSubmission creates a Pending task from an immutable submission.
func NewTaskFromSubmission(input Submission, now time.Time) (Task, error) {
	if input.TaskID == "" {
		return Task{}, fmt.Errorf("task ID is empty: %w", ErrInvalidSubmission)
	}
	if input.IdempotencyKey == "" {
		return Task{}, fmt.Errorf("idempotency key is empty: %w", ErrInvalidSubmission)
	}
	if input.TaskType == "" {
		return Task{}, fmt.Errorf("task type is empty: %w", ErrInvalidSubmission)
	}
	if input.MaxAttempts < 1 {
		return Task{}, fmt.Errorf("max attempts %d: %w", input.MaxAttempts, ErrInvalidSubmission)
	}

	utcNow := now.UTC()
	payload := append([]byte{}, input.Payload...)
	return Task{
		ID:             input.TaskID,
		IdempotencyKey: input.IdempotencyKey,
		Type:           input.TaskType,
		Payload:        payload,
		PayloadHash:    submissionHash(input.TaskType, payload, input.MaxAttempts),
		State:          Pending,
		MaxAttempts:    input.MaxAttempts,
		NextRunAt:      &utcNow,
		CreatedAt:      utcNow,
		UpdatedAt:      utcNow,
	}, nil
}

// SameSubmission reports whether input has the same task comparison tuple.
func (t Task) SameSubmission(input Submission) bool {
	if t.Type != input.TaskType || t.MaxAttempts != input.MaxAttempts {
		return false
	}
	if t.PayloadHash != submissionHash(input.TaskType, input.Payload, input.MaxAttempts) {
		return false
	}
	return bytes.Equal(t.Payload, input.Payload)
}

// ValidateTransition reports whether a task may move from one state to another.
func ValidateTransition(from, to State) error {
	allowed := (from == Pending && (to == Running || to == Cancelled)) ||
		(from == Running && (to == Succeeded || to == RetryWaiting || to == Failed || to == Cancelled)) ||
		(from == RetryWaiting && (to == Running || to == Cancelled))
	if allowed {
		return nil
	}

	return fmt.Errorf("from %q to %q: %w", from, to, ErrInvalidTransition)
}

// Next returns the following attempt number.
func (a Attempt) Next() (Attempt, error) {
	if a == Attempt(math.MaxUint64) {
		return 0, fmt.Errorf("attempt %d: %w", a, ErrCounterOverflow)
	}
	return a + 1, nil
}

// Next returns the following fencing token.
func (t FencingToken) Next() (FencingToken, error) {
	if t == FencingToken(math.MaxUint64) {
		return 0, fmt.Errorf("fencing token %d: %w", t, ErrCounterOverflow)
	}
	return t + 1, nil
}

func submissionHash(taskType string, payload []byte, maxAttempts Attempt) [sha256.Size]byte {
	hash := sha256.New()
	writeLengthPrefixed(hash, []byte(taskType))
	writeLengthPrefixed(hash, payload)

	var attempts [8]byte
	binary.BigEndian.PutUint64(attempts[:], uint64(maxAttempts))
	_, _ = hash.Write(attempts[:])

	var result [sha256.Size]byte
	copy(result[:], hash.Sum(nil))
	return result
}

func writeLengthPrefixed(hash interface{ Write([]byte) (int, error) }, value []byte) {
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(value)))
	_, _ = hash.Write(length[:])
	_, _ = hash.Write(value)
}
