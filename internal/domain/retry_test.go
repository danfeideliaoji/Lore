package domain

import (
	"errors"
	"math"
	"testing"
	"time"
)

type fixedJitter struct {
	duration time.Duration
	calls    int
	maxes    []time.Duration
}

func (j *fixedJitter) Duration(max time.Duration) time.Duration {
	j.calls++
	j.maxes = append(j.maxes, max)
	return j.duration
}

type fixedRandomSource struct {
	value  uint64
	calls  int
	bounds []uint64
}

func (s *fixedRandomSource) Uint64N(bound uint64) uint64 {
	s.calls++
	s.bounds = append(s.bounds, bound)
	return s.value
}

func TestNewUniformJitterRejectsNilSource(t *testing.T) {
	t.Parallel()

	var typedNil *fixedRandomSource
	tests := []struct {
		name   string
		source RandomSource
	}{
		{name: "nil interface"},
		{name: "typed nil pointer", source: typedNil},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := NewUniformJitter(tt.source)
			if !errors.Is(err, ErrInvalidJitter) {
				t.Fatalf("NewUniformJitter() error = %v, want errors.Is(..., ErrInvalidJitter)", err)
			}
		})
	}
}

func TestUniformJitterZeroValuePositiveMaximumReturnsZero(t *testing.T) {
	t.Parallel()

	if got := (UniformJitter{}).Duration(time.Nanosecond); got != 0 {
		t.Fatalf("UniformJitter{}.Duration(1ns) = %s, want 0", got)
	}
}

func TestUniformJitterDurationZeroDoesNotCallSource(t *testing.T) {
	t.Parallel()

	source := &fixedRandomSource{value: 99}
	jitter, err := NewUniformJitter(source)
	if err != nil {
		t.Fatalf("NewUniformJitter() error = %v, want nil", err)
	}

	if got := jitter.Duration(0); got != 0 {
		t.Fatalf("Duration(0) = %s, want 0", got)
	}
	if source.calls != 0 {
		t.Fatalf("Uint64N() calls = %d, want 0", source.calls)
	}
}

func TestUniformJitterDurationNegativeDoesNotCallSource(t *testing.T) {
	t.Parallel()

	source := &fixedRandomSource{value: 99}
	jitter, err := NewUniformJitter(source)
	if err != nil {
		t.Fatalf("NewUniformJitter() error = %v, want nil", err)
	}

	if got := jitter.Duration(-time.Nanosecond); got != 0 {
		t.Fatalf("Duration(-1ns) = %s, want 0", got)
	}
	if source.calls != 0 {
		t.Fatalf("Uint64N() calls = %d, want 0", source.calls)
	}
}

func TestUniformJitterDurationIncludesUpperBound(t *testing.T) {
	t.Parallel()

	max := 42 * time.Nanosecond
	source := &fixedRandomSource{value: uint64(max)}
	jitter, err := NewUniformJitter(source)
	if err != nil {
		t.Fatalf("NewUniformJitter() error = %v, want nil", err)
	}

	if got := jitter.Duration(max); got != max {
		t.Fatalf("Duration(%s) = %s, want %s", max, got, max)
	}
	if source.calls != 1 {
		t.Fatalf("Uint64N() calls = %d, want 1", source.calls)
	}
	if len(source.bounds) != 1 || source.bounds[0] != uint64(max)+1 {
		t.Fatalf("Uint64N() bounds = %v, want [%d]", source.bounds, uint64(max)+1)
	}
}

func TestUniformJitterDurationMaxInt64UsesSafeInclusiveBound(t *testing.T) {
	t.Parallel()

	max := time.Duration(math.MaxInt64)
	source := &fixedRandomSource{value: uint64(max)}
	jitter, err := NewUniformJitter(source)
	if err != nil {
		t.Fatalf("NewUniformJitter() error = %v, want nil", err)
	}

	if got := jitter.Duration(max); got != max {
		t.Fatalf("Duration(%s) = %s, want %s", max, got, max)
	}
	if source.calls != 1 {
		t.Fatalf("Uint64N() calls = %d, want 1", source.calls)
	}
	wantBound := uint64(math.MaxInt64) + 1
	if len(source.bounds) != 1 || source.bounds[0] != wantBound {
		t.Fatalf("Uint64N() bounds = %v, want [%d]", source.bounds, wantBound)
	}
}

func TestRetryPolicyDelayAfterFailureExponentialCaps(t *testing.T) {
	t.Parallel()

	policy := RetryPolicy{BaseBackoff: time.Second, MaxBackoff: 10 * time.Second}
	tests := []struct {
		name    string
		attempt Attempt
		wantCap time.Duration
	}{
		{name: "first failure", attempt: 1, wantCap: time.Second},
		{name: "second failure", attempt: 2, wantCap: 2 * time.Second},
		{name: "third failure", attempt: 3, wantCap: 4 * time.Second},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			jitter := &fixedJitter{duration: tt.wantCap}
			got, err := policy.DelayAfterFailure(tt.attempt, jitter)
			if err != nil {
				t.Fatalf("DelayAfterFailure() error = %v, want nil", err)
			}
			if got != tt.wantCap {
				t.Fatalf("DelayAfterFailure() = %s, want %s", got, tt.wantCap)
			}
			if jitter.calls != 1 {
				t.Fatalf("Jitter.Duration() calls = %d, want 1", jitter.calls)
			}
			if len(jitter.maxes) != 1 || jitter.maxes[0] != tt.wantCap {
				t.Fatalf("Jitter.Duration() maxes = %v, want [%s]", jitter.maxes, tt.wantCap)
			}
		})
	}
}

func TestRetryPolicyDelayAfterFailureCapsAtMaximum(t *testing.T) {
	t.Parallel()

	policy := RetryPolicy{BaseBackoff: 3 * time.Second, MaxBackoff: 10 * time.Second}
	jitter := &fixedJitter{duration: 7 * time.Second}

	got, err := policy.DelayAfterFailure(3, jitter)
	if err != nil {
		t.Fatalf("DelayAfterFailure() error = %v, want nil", err)
	}
	if got != 7*time.Second {
		t.Fatalf("DelayAfterFailure() = %s, want 7s", got)
	}
	if jitter.calls != 1 || len(jitter.maxes) != 1 || jitter.maxes[0] != 10*time.Second {
		t.Fatalf("Jitter.Duration() calls/maxes = %d/%v, want 1/[10s]", jitter.calls, jitter.maxes)
	}
}

func TestRetryPolicyDelayAfterFailureLargeAttemptUsesMaximum(t *testing.T) {
	t.Parallel()

	policy := RetryPolicy{BaseBackoff: time.Nanosecond, MaxBackoff: 5 * time.Second}
	jitter := &fixedJitter{duration: 5 * time.Second}

	got, err := policy.DelayAfterFailure(Attempt(math.MaxUint64), jitter)
	if err != nil {
		t.Fatalf("DelayAfterFailure() error = %v, want nil", err)
	}
	if got != 5*time.Second {
		t.Fatalf("DelayAfterFailure() = %s, want 5s", got)
	}
	if jitter.calls != 1 || len(jitter.maxes) != 1 || jitter.maxes[0] != 5*time.Second {
		t.Fatalf("Jitter.Duration() calls/maxes = %d/%v, want 1/[5s]", jitter.calls, jitter.maxes)
	}
}

func TestRetryPolicyDelayAfterFailureLargeAttemptUsesMaximumDuration(t *testing.T) {
	t.Parallel()

	maxBackoff := time.Duration(math.MaxInt64)
	policy := RetryPolicy{BaseBackoff: time.Nanosecond, MaxBackoff: maxBackoff}
	jitter := &fixedJitter{duration: maxBackoff}

	got, err := policy.DelayAfterFailure(Attempt(math.MaxUint64), jitter)
	if err != nil {
		t.Fatalf("DelayAfterFailure() error = %v, want nil", err)
	}
	if got != maxBackoff {
		t.Fatalf("DelayAfterFailure() = %s, want %s", got, maxBackoff)
	}
	if jitter.calls != 1 || len(jitter.maxes) != 1 || jitter.maxes[0] != maxBackoff {
		t.Fatalf("Jitter.Duration() calls/maxes = %d/%v, want 1/[%s]", jitter.calls, jitter.maxes, maxBackoff)
	}
}

func TestRetryPolicyDelayAfterFailureRejectsInvalidInput(t *testing.T) {
	t.Parallel()

	validPolicy := RetryPolicy{BaseBackoff: time.Second, MaxBackoff: 2 * time.Second}
	validJitter := &fixedJitter{}

	tests := []struct {
		name    string
		policy  RetryPolicy
		attempt Attempt
		jitter  Jitter
		want    error
	}{
		{
			name:    "non-positive base backoff",
			policy:  RetryPolicy{BaseBackoff: 0, MaxBackoff: time.Second},
			attempt: 1,
			jitter:  validJitter,
			want:    ErrInvalidRetryPolicy,
		},
		{
			name:    "negative base backoff",
			policy:  RetryPolicy{BaseBackoff: -time.Second, MaxBackoff: time.Second},
			attempt: 1,
			jitter:  validJitter,
			want:    ErrInvalidRetryPolicy,
		},
		{
			name:    "non-positive max backoff",
			policy:  RetryPolicy{BaseBackoff: time.Second, MaxBackoff: 0},
			attempt: 1,
			jitter:  validJitter,
			want:    ErrInvalidRetryPolicy,
		},
		{
			name:    "negative max backoff",
			policy:  RetryPolicy{BaseBackoff: time.Second, MaxBackoff: -time.Second},
			attempt: 1,
			jitter:  validJitter,
			want:    ErrInvalidRetryPolicy,
		},
		{
			name:    "maximum below base",
			policy:  RetryPolicy{BaseBackoff: 2 * time.Second, MaxBackoff: time.Second},
			attempt: 1,
			jitter:  validJitter,
			want:    ErrInvalidRetryPolicy,
		},
		{
			name:    "zero attempt",
			policy:  validPolicy,
			attempt: 0,
			jitter:  validJitter,
			want:    ErrInvalidAttempt,
		},
		{
			name:    "nil jitter",
			policy:  validPolicy,
			attempt: 1,
			jitter:  nil,
			want:    ErrInvalidJitter,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := tt.policy.DelayAfterFailure(tt.attempt, tt.jitter)
			if !errors.Is(err, tt.want) {
				t.Fatalf("DelayAfterFailure() error = %v, want errors.Is(..., %v)", err, tt.want)
			}
		})
	}
}

func TestRetryPolicyDelayAfterFailureRejectsTypedNilJitter(t *testing.T) {
	t.Parallel()

	policy := RetryPolicy{BaseBackoff: time.Second, MaxBackoff: 2 * time.Second}
	var jitter *fixedJitter

	_, err := policy.DelayAfterFailure(1, jitter)
	if !errors.Is(err, ErrInvalidJitter) {
		t.Fatalf("DelayAfterFailure() error = %v, want errors.Is(..., ErrInvalidJitter)", err)
	}
}

func TestRetryPolicyDelayAfterFailureRejectsOutOfRangeJitter(t *testing.T) {
	t.Parallel()

	policy := RetryPolicy{BaseBackoff: time.Second, MaxBackoff: 2 * time.Second}
	tests := []struct {
		name     string
		duration time.Duration
	}{
		{name: "negative delay", duration: -time.Nanosecond},
		{name: "delay above cap", duration: time.Second + time.Nanosecond},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			jitter := &fixedJitter{duration: tt.duration}
			_, err := policy.DelayAfterFailure(1, jitter)
			if !errors.Is(err, ErrInvalidJitter) {
				t.Fatalf("DelayAfterFailure() error = %v, want errors.Is(..., ErrInvalidJitter)", err)
			}
			if jitter.calls != 1 || len(jitter.maxes) != 1 || jitter.maxes[0] != time.Second {
				t.Fatalf("Jitter.Duration() calls/maxes = %d/%v, want 1/[1s]", jitter.calls, jitter.maxes)
			}
		})
	}
}
