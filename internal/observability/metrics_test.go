package observability

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"task-platform/internal/domain"
)

func TestRegistryRendersBoundedPrometheusMetrics(t *testing.T) {
	registry := NewRegistry()
	registry.RecordTaskOperation("acquire", domain.Running)
	registry.RecordTaskOperation("untrusted-operation", domain.State("untrusted-state"))
	registry.RecordLeaseRejected()
	registry.ObserveScheduleDelay(25 * time.Millisecond)
	registry.HandlerFinished("succeeded", 12*time.Millisecond)
	registry.HandlerFinished("untrusted-outcome", time.Second)
	registry.SetTaskStateCount(domain.Pending, 3)
	registry.SetTaskStateCount(domain.State("untrusted-state"), 99)
	registry.SetActiveTaskSource(activeTaskSource{count: 2})

	var output bytes.Buffer
	if err := registry.WritePrometheus(&output); err != nil {
		t.Fatalf("WritePrometheus() error = %v, want nil", err)
	}
	text := output.String()
	for _, want := range []string{
		`task_platform_task_operations_total{operation="acquire",state="Running"} 1`,
		"task_platform_lease_rejections_total 1",
		"task_platform_schedule_delay_milliseconds_sum 25",
		"task_platform_schedule_delay_milliseconds_count 1",
		`task_platform_tasks_by_state{state="Pending"} 3`,
		"task_platform_worker_active_tasks 2",
		`task_platform_handler_executions_total{outcome="succeeded"} 1`,
		`task_platform_handler_duration_milliseconds_sum{outcome="succeeded"} 12`,
		`task_platform_handler_duration_milliseconds_count{outcome="succeeded"} 1`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("metrics missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "untrusted-operation") || strings.Contains(text, "untrusted-state") || strings.Contains(text, "untrusted-outcome") {
		t.Fatalf("metrics contain unbounded task-controlled label:\n%s", text)
	}
}

func TestRegistryClampsNegativeActiveTaskSourceCount(t *testing.T) {
	registry := NewRegistry()
	registry.SetActiveTaskSource(activeTaskSource{count: -1})

	var output bytes.Buffer
	if err := registry.WritePrometheus(&output); err != nil {
		t.Fatalf("WritePrometheus() error = %v, want nil", err)
	}
	if !strings.Contains(output.String(), "task_platform_worker_active_tasks 0") {
		t.Fatalf("active task metric = %q, want clamped zero", output.String())
	}
}

type activeTaskSource struct{ count int }

func (s activeTaskSource) ActiveTaskCount() int { return s.count }
