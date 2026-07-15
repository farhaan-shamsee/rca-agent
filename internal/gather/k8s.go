package gather

import (
	"context"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// Compile-time interface check.
var _ Gatherer = (*K8sGatherer)(nil)

// K8sGatherer collects warning events from a Kubernetes cluster.
type K8sGatherer struct {
	kubeconfig string
	namespace  string
	since      time.Duration
	clientset  kubernetes.Interface
}

// NewK8sGatherer creates a K8sGatherer. If kubeconfig is empty, it tries
// in-cluster config first, then falls back to the default kubeconfig location.
func NewK8sGatherer(kubeconfig, namespace string, since time.Duration) *K8sGatherer {
	return &K8sGatherer{
		kubeconfig: kubeconfig,
		namespace:  namespace,
		since:      since,
	}
}

// Gather collects recent warning events from the cluster.
func (g *K8sGatherer) Gather(ctx context.Context) (*Result, error) {
	client, err := g.getClient()
	if err != nil {
		return nil, fmt.Errorf("k8s events: %w", err)
	}

	var header string
	if v, err := client.Discovery().ServerVersion(); err == nil && v.GitVersion != "" {
		header = fmt.Sprintf("Server Version: %s\n", v.GitVersion)
	}

	events, err := client.CoreV1().Events(g.namespace).List(ctx, metav1.ListOptions{
		FieldSelector: "type=Warning",
	})
	if err != nil {
		return nil, fmt.Errorf("k8s events: list: %w", err)
	}

	cutoff := time.Now().Add(-g.since)
	var lines []string

	for _, e := range events.Items {
		ts := eventTime(e)
		if ts.Before(cutoff) {
			continue
		}
		lines = append(lines, fmt.Sprintf("[%s] %s/%s (%s): %s",
			ts.Format(time.RFC3339),
			e.InvolvedObject.Namespace, e.InvolvedObject.Name,
			e.Reason, e.Message))
	}

	data := header + strings.Join(lines, "\n")
	return &Result{Source: "Kubernetes Warning Events", Data: data}, nil
}

func (g *K8sGatherer) getClient() (kubernetes.Interface, error) {
	if g.clientset != nil {
		return g.clientset, nil
	}

	var config *rest.Config
	var err error

	if g.kubeconfig != "" {
		config, err = clientcmd.BuildConfigFromFlags("", g.kubeconfig)
	} else {
		config, err = rest.InClusterConfig()
		if err != nil {
			config, err = clientcmd.BuildConfigFromFlags("", clientcmd.RecommendedHomeFile)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("build config: %w", err)
	}

	cs, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("create clientset: %w", err)
	}

	g.clientset = cs
	return cs, nil
}

func eventTime(e corev1.Event) time.Time {
	if !e.EventTime.IsZero() {
		return e.EventTime.Time
	}
	if !e.LastTimestamp.IsZero() {
		return e.LastTimestamp.Time
	}
	return e.FirstTimestamp.Time
}
