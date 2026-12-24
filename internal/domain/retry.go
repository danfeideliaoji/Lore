package domain

import (
	"errors"
	"fmt"
	"reflect"
	"time"
)

var (
	// ErrInvalidRetryPolicy indicates that a retry policy has invalid backoff bounds.
	ErrInvalidRetryPolicy = errors.New("invalid retry policy")
	// ErrInvalidAttempt indicates that an attempt cannot be used for retry scheduling.
	ErrInvalidAttempt = errors.New("invalid retry attempt")
	// ErrInvalidJitter indicates that a jitter source is absent or returned an invalid delay.
	ErrInvalidJitter = errors.New("invalid retry jitter")
)

// Jitter samples a retry delay no greater than max.
type Jitter interface {
	Duration(max time.Duration) time.Duration
}

// RandomSource uniformly samples an integer from [0, n).
type RandomSource interface {
	Uint64N(n uint64) uint64
}

// UniformJitter samples a full-jitter delay from an injected random source.
type UniformJitter struct {
	source RandomSource
}

// NewUniformJitter creates a jitter sampler backed by source.
func NewUniformJitter(source RandomSource) (UniformJitter, error) {
	if isNil(source) {
		return UniformJitter{}, fmt.Errorf("random source is nil: %w", ErrInvalidJitter)
	}
	return UniformJitter{source: source}, nil
}

// Duration samples uniformly from [0, max].
func (j UniformJitter) Duration(max time.Duration) time.Duration {
	if max <= 0 || isNil(j.source) {
		return 0
	}
	return time.Duration(j.source.Uint64N(uint64(max) + 1))
}

// RetryPolicy defines the exponential-backoff bounds for retry scheduling.
type RetryPolicy struct {
	BaseBackoff time.Duration
	MaxBackoff  time.Duration
}

// DelayAfterFailure returns a full-jitter retry delay for a failed attempt.
func (p RetryPolicy) DelayAfterFailure(attempt Attempt, jitter Jitter) (time.Duration, error) {
	if p.BaseBackoff <= 0 || p.MaxBackoff <= 0 || p.MaxBackoff < p.BaseBackoff {
		return 0, fmt.Errorf("base backoff %s, max backoff %s: %w", p.BaseBackoff, p.MaxBackoff, ErrInvalidRetryPolicy)
	}
	if attempt < 1 {
		return 0, fmt.Errorf("attempt %d: %w", attempt, ErrInvalidAttempt)
	}
	if isNilJitter(jitter) {
		return 0, fmt.Errorf("jitter is nil: %w", ErrInvalidJitter)
	}

	cap := p.BaseBackoff
	for current := Attempt(1); current < attempt && cap < p.MaxBackoff; current++ {
		if cap > p.MaxBackoff/2 {
			cap = p.MaxBackoff
			continue
		}
		cap *= 2
	}

	delay := jitter.Duration(cap)
	if delay < 0 || delay > cap {
		return 0, fmt.Errorf("jitter delay %s outside [0, %s]: %w", delay, cap, ErrInvalidJitter)
	}
	return delay, nil
}

func isNilJitter(jitter Jitter) bool {
	return isNil(jitter)
}

func isNil(value interface{}) bool {
	if value == nil {
		return true
	}

	reflectValue := reflect.ValueOf(value)
	switch reflectValue.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflectValue.IsNil()
	default:
		return false
	}
}
