package gather

import (
	"context"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestK8sGatherer(t *testing.T) {
	now := time.Now()

	t.Run("collects warning events", func(t *testing.T) {
		cs := fake.NewSimpleClientset(&corev1.EventList{
			Items: []corev1.Event{
				{
					ObjectMeta: metav1.ObjectMeta{Name: "evt-1", Namespace: "default"},
					Type:       "Warning",
					Reason:     "BackOff",
					Message:    "Back-off restarting failed container",
					LastTimestamp: metav1.Time{Time: now.Add(-10 * time.Minute)},
					InvolvedObject: corev1.ObjectReference{
						Name:      "my-pod",
						Namespace: "default",
					},
				},
				{
					ObjectMeta: metav1.ObjectMeta{Name: "evt-2", Namespace: "default"},
					Type:       "Normal",
					Reason:     "Scheduled",
					Message:    "Successfully assigned",
					LastTimestamp: metav1.Time{Time: now.Add(-5 * time.Minute)},
					InvolvedObject: corev1.ObjectReference{
						Name:      "other-pod",
						Namespace: "default",
					},
				},
			},
		})

		g := &K8sGatherer{
			namespace: "",
			since:     1 * time.Hour,
			clientset: cs,
		}

		r, err := g.Gather(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if r.Source != "Kubernetes Warning Events" {
			t.Errorf("source = %q, want %q", r.Source, "Kubernetes Warning Events")
		}
		if !strings.Contains(r.Data, "my-pod") {
			t.Errorf("data missing warning event pod name: %s", r.Data)
		}
		if !strings.Contains(r.Data, "BackOff") {
			t.Errorf("data missing reason: %s", r.Data)
		}
	})

	t.Run("filters by namespace", func(t *testing.T) {
		cs := fake.NewSimpleClientset(&corev1.EventList{
			Items: []corev1.Event{
				{
					ObjectMeta: metav1.ObjectMeta{Name: "evt-1", Namespace: "kube-system"},
					Type:       "Warning",
					Reason:     "FailedMount",
					Message:    "Unable to mount volume",
					LastTimestamp: metav1.Time{Time: now.Add(-5 * time.Minute)},
					InvolvedObject: corev1.ObjectReference{
						Name:      "sys-pod",
						Namespace: "kube-system",
					},
				},
			},
		})

		g := &K8sGatherer{
			namespace: "kube-system",
			since:     1 * time.Hour,
			clientset: cs,
		}

		r, err := g.Gather(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(r.Data, "sys-pod") {
			t.Errorf("data missing namespaced event: %s", r.Data)
		}
	})

	t.Run("old events filtered out", func(t *testing.T) {
		cs := fake.NewSimpleClientset(&corev1.EventList{
			Items: []corev1.Event{
				{
					ObjectMeta: metav1.ObjectMeta{Name: "old-evt", Namespace: "default"},
					Type:       "Warning",
					Reason:     "OldReason",
					Message:    "old event",
					LastTimestamp: metav1.Time{Time: now.Add(-48 * time.Hour)},
					InvolvedObject: corev1.ObjectReference{
						Name:      "old-pod",
						Namespace: "default",
					},
				},
			},
		})

		g := &K8sGatherer{
			namespace: "",
			since:     1 * time.Hour,
			clientset: cs,
		}

		r, err := g.Gather(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Contains(r.Data, "OldReason") {
			t.Errorf("old event should have been filtered out, got %q", r.Data)
		}
	})

	t.Run("no events returns empty", func(t *testing.T) {
		cs := fake.NewSimpleClientset()

		g := &K8sGatherer{
			namespace: "",
			since:     1 * time.Hour,
			clientset: cs,
		}

		r, err := g.Gather(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Contains(r.Data, "Warning") {
			t.Errorf("expected no warning events, got %q", r.Data)
		}
	})
}

func TestEventTime(t *testing.T) {
	now := time.Now()

	t.Run("prefers EventTime", func(t *testing.T) {
		e := corev1.Event{
			EventTime:     metav1.MicroTime{Time: now},
			LastTimestamp:  metav1.Time{Time: now.Add(-1 * time.Hour)},
			FirstTimestamp: metav1.Time{Time: now.Add(-2 * time.Hour)},
		}
		got := eventTime(e)
		if !got.Equal(now) {
			t.Errorf("got %v, want %v", got, now)
		}
	})

	t.Run("falls back to LastTimestamp", func(t *testing.T) {
		e := corev1.Event{
			LastTimestamp:  metav1.Time{Time: now},
			FirstTimestamp: metav1.Time{Time: now.Add(-1 * time.Hour)},
		}
		got := eventTime(e)
		if !got.Equal(now) {
			t.Errorf("got %v, want %v", got, now)
		}
	})

	t.Run("falls back to FirstTimestamp", func(t *testing.T) {
		e := corev1.Event{
			FirstTimestamp: metav1.Time{Time: now},
		}
		got := eventTime(e)
		if !got.Equal(now) {
			t.Errorf("got %v, want %v", got, now)
		}
	})
}
