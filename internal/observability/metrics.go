// Package observability exposes bounded, monitoring-only process metrics.
package observability

import (
	"bytes"
	"fmt"
	"io"
	"sync"
	"time"

	"task-platform/internal/domain"
)

var taskOperations = []string{"submit", "cancel", "acquire", "renew", "complete", "fail"}
var taskStates = []domain.State{domain.Pending, domain.Running, domain.RetryWaiting, domain.Succeeded, domain.Failed, domain.Cancelled}
var handlerOutcomes = []string{"succeeded", "retryable_failure", "permanent_failure"}

// ActiveTaskSource supplies a monitoring-only Worker active-task snapshot.
// It is read only when metrics are rendered, never from a Worker task slot.
type ActiveTaskSource interface {
	ActiveTaskCount() int
}

// Registry contains only fixed-series process counters and gauges.
type Registry struct {
	mu                     sync.Mutex
	taskOperations         map[string]map[domain.State]uint64
	taskStateCounts        map[domain.State]uint64
	leaseRejections        uint64
	scheduleDelayMillisSum int64
	scheduleDelayCount     uint64
	handlerExecutions      map[string]uint64
	handlerDurationMillis  map[string]int64
	handlerDurationCount   map[string]uint64
	activeTaskSource       ActiveTaskSource
}

// NewRegistry constructs an empty registry with no task-controlled labels.
func NewRegistry() *Registry {
	operations := make(map[string]map[domain.State]uint64, len(taskOperations))
	for _, operation := range taskOperations {
		states := make(map[domain.State]uint64, len(taskStates))
		for _, state := range taskStates {
			states[state] = 0
		}
		operations[operation] = states
	}
	stateCounts := make(map[domain.State]uint64, len(taskStates))
	for _, state := range taskStates {
		stateCounts[state] = 0
	}
	handlerExecutions := make(map[string]uint64, len(handlerOutcomes))
	handlerDurationMillis := make(map[string]int64, len(handlerOutcomes))
	handlerDurationCount := make(map[string]uint64, len(handlerOutcomes))
	for _, outcome := range handlerOutcomes {
		handlerExecutions[outcome] = 0
		handlerDurationMillis[outcome] = 0
		handlerDurationCount[outcome] = 0
	}
	return &Registry{taskOperations: operations, taskStateCounts: stateCounts, handlerExecutions: handlerExecutions, handlerDurationMillis: handlerDurationMillis, handlerDurationCount: handlerDurationCount}
}

// HandlerFinished records a completed Handler result using only the fixed
// outcome label. Task-controlled data is never accepted as a label.
func (r *Registry) HandlerFinished(outcome string, duration time.Duration) {
	if duration < 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.handlerExecutions[outcome]; !ok {
		return
	}
	r.handlerExecutions[outcome]++
	r.handlerDurationMillis[outcome] += duration.Milliseconds()
	r.handlerDurationCount[outcome]++
}

func (r *Registry) RecordTaskOperation(operation string, state domain.State) {
	r.mu.Lock()
	defer r.mu.Unlock()
	states, ok := r.taskOperations[operation]
	if !ok {
		return
	}
	if _, ok := states[state]; !ok {
		return
	}
	states[state]++
}

func (r *Registry) RecordLeaseRejected() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.leaseRejections++
}

func (r *Registry) ObserveScheduleDelay(delay time.Duration) {
	if delay < 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.scheduleDelayMillisSum += delay.Milliseconds()
	r.scheduleDelayCount++
}

// SetActiveTaskSource configures the source read when rendering the Worker
// active-task gauge. A nil source renders zero.
func (r *Registry) SetActiveTaskSource(source ActiveTaskSource) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.activeTaskSource = source
}

func (r *Registry) SetTaskStateCount(state domain.State, value uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.taskStateCounts[state]; ok {
		r.taskStateCounts[state] = value
	}
}

func (r *Registry) SetTaskStateCounts(counts map[domain.State]uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for state := range r.taskStateCounts {
		r.taskStateCounts[state] = counts[state]
	}
}

func (r *Registry) stateCount(state domain.State) uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.taskStateCounts[state]
}

// WritePrometheus renders a consistent Prometheus text exposition snapshot.
func (r *Registry) WritePrometheus(writer io.Writer) error {
	r.mu.Lock()
	var output bytes.Buffer
	fmt.Fprintln(&output, "# TYPE task_platform_task_operations_total counter")
	for _, operation := range taskOperations {
		for _, state := range taskStates {
			fmt.Fprintf(&output, "task_platform_task_operations_total{operation=%q,state=%q} %d\n", operation, state, r.taskOperations[operation][state])
		}
	}
	fmt.Fprintln(&output, "# TYPE task_platform_tasks_by_state gauge")
	for _, state := range taskStates {
		fmt.Fprintf(&output, "task_platform_tasks_by_state{state=%q} %d\n", state, r.taskStateCounts[state])
	}
	fmt.Fprintln(&output, "# TYPE task_platform_lease_rejections_total counter")
	fmt.Fprintf(&output, "task_platform_lease_rejections_total %d\n", r.leaseRejections)
	fmt.Fprintln(&output, "# TYPE task_platform_schedule_delay_milliseconds summary")
	fmt.Fprintf(&output, "task_platform_schedule_delay_milliseconds_sum %d\n", r.scheduleDelayMillisSum)
	fmt.Fprintf(&output, "task_platform_schedule_delay_milliseconds_count %d\n", r.scheduleDelayCount)
	fmt.Fprintln(&output, "# TYPE task_platform_handler_executions_total counter")
	for _, outcome := range handlerOutcomes {
		fmt.Fprintf(&output, "task_platform_handler_executions_total{outcome=%q} %d\n", outcome, r.handlerExecutions[outcome])
	}
	fmt.Fprintln(&output, "# TYPE task_platform_handler_duration_milliseconds summary")
	for _, outcome := range handlerOutcomes {
		fmt.Fprintf(&output, "task_platform_handler_duration_milliseconds_sum{outcome=%q} %d\n", outcome, r.handlerDurationMillis[outcome])
		fmt.Fprintf(&output, "task_platform_handler_duration_milliseconds_count{outcome=%q} %d\n", outcome, r.handlerDurationCount[outcome])
	}
	source := r.activeTaskSource
	r.mu.Unlock()

	activeWorkerTasks := 0
	if source != nil {
		activeWorkerTasks = source.ActiveTaskCount()
		if activeWorkerTasks < 0 {
			activeWorkerTasks = 0
		}
	}
	fmt.Fprintln(&output, "# TYPE task_platform_worker_active_tasks gauge")
	fmt.Fprintf(&output, "task_platform_worker_active_tasks %d\n", activeWorkerTasks)
	_, err := writer.Write(output.Bytes())
	return err
}
