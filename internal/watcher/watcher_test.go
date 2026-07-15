package watcher

import (
	"context"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
)

func TestIsFixEvent(t *testing.T) {
	tests := []struct {
		name      string
		eventType string
		reason    string
		want      bool
	}{
		{name: "normal Started event", eventType: "Normal", reason: "Started", want: true},
		{name: "normal Pulled event", eventType: "Normal", reason: "Pulled", want: true},
		{name: "normal Scheduled event", eventType: "Normal", reason: "Scheduled", want: true},
		{name: "warning event", eventType: "Warning", reason: "Started", want: false},
		{name: "normal event with unknown reason", eventType: "Normal", reason: "Unknown", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &corev1.Event{
				Type:   tt.eventType,
				Reason: tt.reason,
			}
			got := isFixEvent(e)
			if got != tt.want {
				t.Fatalf("isFixEvent() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStripPodSuffix(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "deployment style pod name", in: "nginx-658cc85f8c-9l7q2", want: "nginx"},
		{name: "statefulset style pod name", in: "redis-0", want: "redis-0"},
		{name: "already short name", in: "api", want: "api"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripPodSuffix(tt.in)
			if got != tt.want {
				t.Fatalf("stripPodSuffix(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestWorkloadKeyForPod(t *testing.T) {
	e := corev1.Event{
		InvolvedObject: corev1.ObjectReference{
			Namespace: "demo",
			Kind:      "Pod",
			Name:      "nginx-658cc85f8c-9l7q2",
		},
	}

	got := workloadKey(e)
	want := "demo/workload/nginx"
	if got != want {
		t.Fatalf("workloadKey() = %q, want %q", got, want)
	}
}

func TestTrackerCheckRecoveriesFiresOnce(t *testing.T) {
	tracker := newIncidentTracker(10*time.Minute, 10*time.Millisecond)
	e := corev1.Event{
		Type:   "Warning",
		Reason: "BackOff",
		InvolvedObject: corev1.ObjectReference{
			Namespace: "demo",
			Kind:      "Pod",
			Name:      "nginx-658cc85f8c-9l7q2",
		},
	}

	tracker.recordEvent(context.Background(), e, nil)
	key := workloadKey(e)

	tracker.mu.Lock()
	tracker.workloads[key].lastWarning = time.Now().Add(-time.Second)
	tracker.mu.Unlock()

	incCh := make(chan Incident, 2)
	cb := func(_ context.Context, i Incident) {
		incCh <- i
	}

	tracker.checkRecoveries(context.Background(), cb)

	select {
	case inc := <-incCh:
		if inc.Namespace != "demo" {
			t.Fatalf("incident namespace = %q, want demo", inc.Namespace)
		}
		if inc.Workload != "workload/nginx" {
			t.Fatalf("incident workload = %q, want workload/nginx", inc.Workload)
		}
		if !strings.Contains(inc.Description, "BackOff") {
			t.Fatalf("incident description missing reason: %q", inc.Description)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected incident callback to fire")
	}

	tracker.checkRecoveries(context.Background(), cb)
	select {
	case <-incCh:
		t.Fatal("unexpected second callback for same incident window")
	case <-time.After(100 * time.Millisecond):
		// Expected: no second callback.
	}
}

func TestTrackerRecordEventHonorsCooldown(t *testing.T) {
	tracker := newIncidentTracker(5*time.Minute, 10*time.Millisecond)
	e := corev1.Event{
		Type:   "Warning",
		Reason: "BackOff",
		InvolvedObject: corev1.ObjectReference{
			Namespace: "demo",
			Kind:      "Pod",
			Name:      "nginx-658cc85f8c-9l7q2",
		},
	}

	key := workloadKey(e)
	tracker.workloads[key] = &workloadState{
		events:      []corev1.Event{e},
		lastWarning: time.Now().Add(-time.Second),
		lastRCATime: time.Now(),
		fired:       true,
	}

	tracker.recordEvent(context.Background(), e, nil)

	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	state := tracker.workloads[key]
	if len(state.events) != 1 {
		t.Fatalf("cooldown should block event append, got %d events", len(state.events))
	}
	if !state.fired {
		t.Fatal("cooldown path should not reset fired state")
	}
}

func TestConfigAcceptsMultipleSourceRepos(t *testing.T) {
	cfg := Config{
		Kubeconfig:     "/path/to/kubeconfig",
		Namespace:      "default",
		CooldownWindow: 10 * time.Minute,
		RecoveryDelay:  3 * time.Minute,
		SourceRepos:    []string{"/app/repo1", "/app/repo2", "/app/repo3"},
		OnIncident:     func(_ context.Context, _ Incident) {},
	}

	if len(cfg.SourceRepos) != 3 {
		t.Fatalf("Config.SourceRepos = %d, want 3", len(cfg.SourceRepos))
	}
	if cfg.SourceRepos[0] != "/app/repo1" || cfg.SourceRepos[2] != "/app/repo3" {
		t.Fatalf("Config.SourceRepos not set correctly: %v", cfg.SourceRepos)
	}
}

func TestTrackerDetectRestartRecovery(t *testing.T) {
	tracker := newIncidentTracker(10*time.Minute, 10*time.Millisecond)

	// Record a warning event.
	warningEvent := corev1.Event{
		Type:   "Warning",
		Reason: "CrashLoopBackOff",
		InvolvedObject: corev1.ObjectReference{
			Namespace: "demo",
			Kind:      "Pod",
			Name:      "nginx-658cc85f8c-9l7q2",
		},
	}

	tracker.recordEvent(context.Background(), warningEvent, nil)
	key := workloadKey(warningEvent)

	// Verify workload has warnings recorded.
	tracker.mu.Lock()
	if !tracker.workloads[key].hasWarnings {
		t.Fatal("expected hasWarnings to be true after recording warning")
	}
	tracker.mu.Unlock()

	// Record a fix event (Normal event indicating successful start).
	fixEvent := corev1.Event{
		Type:   "Normal",
		Reason: "Started",
		InvolvedObject: corev1.ObjectReference{
			Namespace: "demo",
			Kind:      "Pod",
			Name:      "nginx-658cc85f8c-9l7q2",
		},
	}

	incCh := make(chan Incident, 1)
	cb := func(_ context.Context, i Incident) {
		incCh <- i
	}

	tracker.recordFixEvent(context.Background(), fixEvent, cb)

	// Verify incident was triggered with "restart" FixType.
	select {
	case inc := <-incCh:
		if inc.FixType != "restart" {
			t.Fatalf("incident FixType = %q, want restart", inc.FixType)
		}
		if !strings.Contains(inc.Description, "recovered and restarted") {
			t.Fatalf("incident description doesn't mention restart: %q", inc.Description)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("expected restart incident callback to fire")
	}
}
