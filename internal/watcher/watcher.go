package watcher

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/clientcmd"
)

// IncidentCallback is called when a fix is detected and an RCA should be generated.
type IncidentCallback func(ctx context.Context, incident Incident)

// Incident represents a detected fix — a workload that had warning events and then recovered.
type Incident struct {
	Namespace   string
	Workload    string // e.g. "deployment/nginx"
	Events      []corev1.Event
	RecoveredAt time.Time
	Description string // auto-generated summary for the LLM prompt
	FixType     string // "silence" (warnings subsided) or "restart" (pod recovered from error)
}

// Config holds watcher configuration.
type Config struct {
	Kubeconfig     string
	Namespace      string // empty = cluster-wide
	CooldownWindow time.Duration
	RecoveryDelay  time.Duration // how long to wait after last warning before declaring recovery
	SourceRepos    []string      // source repositories for git context gathering
	GitLabURL      string        // GitLab base URL for commit correlation
	GitLabToken    string        // GitLab PAT
	ProjectID      string        // GitLab project ID or path for commit search
	CommitKeyword  string        // keyword to filter commits
	CommitWindow   string        // time window to search for commits
	OnIncident     IncidentCallback
}

// Watcher watches Kubernetes Warning events and detects fix patterns.
type Watcher struct {
	client  kubernetes.Interface
	cfg     Config
	tracker *incidentTracker
}

// New creates a new event watcher.
func New(cfg Config) (*Watcher, error) {
	client, err := buildClient(cfg.Kubeconfig)
	if err != nil {
		return nil, fmt.Errorf("failed to create kubernetes client: %w", err)
	}

	return &Watcher{
		client:  client,
		cfg:     cfg,
		tracker: newIncidentTracker(cfg.CooldownWindow, cfg.RecoveryDelay),
	}, nil
}

// NewWithClient creates a watcher with an injected client (for testing).
func NewWithClient(client kubernetes.Interface, cfg Config) *Watcher {
	return &Watcher{
		client:  client,
		cfg:     cfg,
		tracker: newIncidentTracker(cfg.CooldownWindow, cfg.RecoveryDelay),
	}
}

// Run starts the informer and blocks until ctx is cancelled.
func (w *Watcher) Run(ctx context.Context) error {
	var factory informers.SharedInformerFactory
	if w.cfg.Namespace != "" {
		factory = informers.NewSharedInformerFactoryWithOptions(
			w.client, 0,
			informers.WithNamespace(w.cfg.Namespace),
		)
	} else {
		factory = informers.NewSharedInformerFactory(w.client, 0)
	}

	eventInformer := factory.Core().V1().Events().Informer()

	eventInformer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj interface{}) {
			event, ok := obj.(*corev1.Event)
			if !ok {
				return
			}
			if event.Type == "Warning" {
				w.tracker.recordEvent(ctx, *event, w.cfg.OnIncident)
			} else if event.Type == "Normal" && isFixEvent(event) {
				w.tracker.recordFixEvent(ctx, *event, w.cfg.OnIncident)
			}
		},
		UpdateFunc: func(_, newObj interface{}) {
			event, ok := newObj.(*corev1.Event)
			if !ok {
				return
			}
			if event.Type == "Warning" {
				w.tracker.recordEvent(ctx, *event, w.cfg.OnIncident)
			} else if event.Type == "Normal" && isFixEvent(event) {
				w.tracker.recordFixEvent(ctx, *event, w.cfg.OnIncident)
			}
		},
	})

	// Start a goroutine to check for recovered workloads.
	go w.tracker.runRecoveryLoop(ctx, w.cfg.OnIncident)

	factory.Start(ctx.Done())
	factory.WaitForCacheSync(ctx.Done())

	fmt.Printf("watcher: watching for Warning events")
	if w.cfg.Namespace != "" {
		fmt.Printf(" in namespace %s", w.cfg.Namespace)
	} else {
		fmt.Printf(" cluster-wide")
	}
	fmt.Printf(" (cooldown=%s, recovery-delay=%s)\n", w.cfg.CooldownWindow, w.cfg.RecoveryDelay)

	<-ctx.Done()
	return ctx.Err()
}

func buildClient(kubeconfig string) (kubernetes.Interface, error) {
	var cfg *rest.Config
	var err error

	if kubeconfig != "" {
		cfg, err = clientcmd.BuildConfigFromFlags("", kubeconfig)
	} else {
		cfg, err = rest.InClusterConfig()
		if err != nil {
			cfg, err = clientcmd.BuildConfigFromFlags("", clientcmd.RecommendedHomeFile)
		}
	}
	if err != nil {
		return nil, err
	}
	return kubernetes.NewForConfig(cfg)
}

// workloadKey returns a dedup key like "namespace/deployment/nginx".
func workloadKey(event corev1.Event) string {
	ref := event.InvolvedObject
	// Try to identify the owning workload from the object reference.
	kind := strings.ToLower(ref.Kind)
	name := ref.Name

	// For Pods, strip the ReplicaSet hash suffix to group by Deployment.
	if kind == "pod" {
		name = stripPodSuffix(name)
		kind = "workload" // we don't know the exact owner kind from the event alone
	}

	return fmt.Sprintf("%s/%s/%s", ref.Namespace, kind, name)
}

// isFixEvent detects Normal events that indicate recovery from errors.
// Examples: "Started" (pod successfully started), "Pulled" (image pulled successfully).
func isFixEvent(e *corev1.Event) bool {
	if e.Type != "Normal" {
		return false
	}
	switch e.Reason {
	case "Started", "Pulled", "Scheduled", "Pulling":
		return true
	}
	return false
}

// stripPodSuffix strips the ReplicaSet hash and pod ID suffix.
// e.g. "nginx-658cc85f8c-9l7q2" → "nginx"
func stripPodSuffix(name string) string {
	parts := strings.Split(name, "-")
	if len(parts) <= 2 {
		return name
	}
	// Walk backwards: last part is pod ID, second-to-last is RS hash (if 8+ hex chars).
	last := parts[len(parts)-1]
	secondLast := parts[len(parts)-2]

	if len(last) >= 5 && len(secondLast) >= 8 {
		return strings.Join(parts[:len(parts)-2], "-")
	}
	return name
}

// incidentTracker groups events by workload and detects recovery.
type incidentTracker struct {
	mu            sync.Mutex
	workloads     map[string]*workloadState
	cooldown      time.Duration
	recoveryDelay time.Duration
}

type workloadState struct {
	events       []corev1.Event
	lastWarning  time.Time
	lastRCATime  time.Time // for cooldown dedup
	fired        bool      // whether we already triggered for this incident window
	hasWarnings  bool      // whether we've seen warning events for this workload
	lastGoodTime time.Time // timestamp of last successful/normal event
}

func newIncidentTracker(cooldown, recoveryDelay time.Duration) *incidentTracker {
	return &incidentTracker{
		workloads:     make(map[string]*workloadState),
		cooldown:      cooldown,
		recoveryDelay: recoveryDelay,
	}
}

func (t *incidentTracker) recordEvent(ctx context.Context, event corev1.Event, cb IncidentCallback) {
	key := workloadKey(event)

	t.mu.Lock()
	defer t.mu.Unlock()

	state, exists := t.workloads[key]
	if !exists {
		state = &workloadState{}
		t.workloads[key] = state
	}

	// If we're in cooldown from a previous RCA, skip.
	if !state.lastRCATime.IsZero() && time.Since(state.lastRCATime) < t.cooldown {
		return
	}

	// If previously fired and new warning arrives, reset for a new incident window.
	if state.fired {
		state.events = nil
		state.fired = false
	}

	state.events = append(state.events, event)
	state.lastWarning = time.Now()
	state.hasWarnings = true
}

// recordFixEvent detects recovery patterns (e.g., pod restart).
func (t *incidentTracker) recordFixEvent(ctx context.Context, event corev1.Event, cb IncidentCallback) {
	key := workloadKey(event)

	t.mu.Lock()
	defer t.mu.Unlock()

	state, exists := t.workloads[key]
	if !exists {
		state = &workloadState{}
		t.workloads[key] = state
	}

	// Only trigger an RCA if this workload had prior warnings and has recovered.
	if !state.hasWarnings || state.fired {
		state.lastGoodTime = time.Now()
		return
	}

	// If we're in cooldown from a previous RCA, skip.
	if !state.lastRCATime.IsZero() && time.Since(state.lastRCATime) < t.cooldown {
		state.lastGoodTime = time.Now()
		return
	}

	// Mark as fired and record RCA time.
	state.fired = true
	state.lastRCATime = time.Now()
	state.lastGoodTime = state.lastRCATime

	incident := buildRestartIncident(key, state.events, state.lastRCATime)

	// Fire callback outside lock.
	go cb(ctx, incident)
}

func buildRestartIncident(key string, events []corev1.Event, recoveredAt time.Time) Incident {
	parts := strings.SplitN(key, "/", 3)
	ns, workload := "", key
	if len(parts) >= 3 {
		ns = parts[0]
		workload = parts[1] + "/" + parts[2]
	}

	// Build a description from the events.
	reasons := make(map[string]int)
	for _, e := range events {
		reasons[e.Reason]++
	}

	var reasonList []string
	for r, count := range reasons {
		reasonList = append(reasonList, fmt.Sprintf("%s (x%d)", r, count))
	}

	desc := fmt.Sprintf("Workload %s in namespace %s experienced warning events: %s. "+
		"Pod recovered and restarted successfully at %s.",
		workload, ns, strings.Join(reasonList, ", "),
		recoveredAt.Format(time.RFC3339))

	return Incident{
		Namespace:   ns,
		Workload:    workload,
		Events:      events,
		RecoveredAt: recoveredAt,
		Description: desc,
		FixType:     "restart",
	}
}

// runRecoveryLoop periodically checks if any workload has gone quiet (recovered).
func (t *incidentTracker) runRecoveryLoop(ctx context.Context, cb IncidentCallback) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			t.checkRecoveries(ctx, cb)
		}
	}
}

func (t *incidentTracker) checkRecoveries(ctx context.Context, cb IncidentCallback) {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := time.Now()
	for key, state := range t.workloads {
		if state.fired || len(state.events) == 0 {
			continue
		}

		// If no new warnings for recoveryDelay, declare recovery.
		if now.Sub(state.lastWarning) >= t.recoveryDelay {
			state.fired = true
			state.lastRCATime = now

			incident := buildIncident(key, state.events, now)

			// Fire callback outside lock.
			go cb(ctx, incident)
		}
	}
}

func buildIncident(key string, events []corev1.Event, recoveredAt time.Time) Incident {
	parts := strings.SplitN(key, "/", 3)
	ns, workload := "", key
	if len(parts) >= 3 {
		ns = parts[0]
		workload = parts[1] + "/" + parts[2]
	}

	// Build a description from the events.
	reasons := make(map[string]int)
	for _, e := range events {
		reasons[e.Reason]++
	}

	var reasonList []string
	for r, count := range reasons {
		reasonList = append(reasonList, fmt.Sprintf("%s (x%d)", r, count))
	}

	desc := fmt.Sprintf("Workload %s in namespace %s experienced warning events: %s. "+
		"Events subsided at %s, suggesting the issue was resolved.",
		workload, ns, strings.Join(reasonList, ", "),
		recoveredAt.Format(time.RFC3339))

	return Incident{
		Namespace:   ns,
		Workload:    workload,
		Events:      events,
		RecoveredAt: recoveredAt,
		Description: desc,
		FixType:     "silence",
	}
}
