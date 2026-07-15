package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/farhaan-shamsee/rca-agent/internal/gather"
	"github.com/farhaan-shamsee/rca-agent/internal/gitpoll"
	"github.com/farhaan-shamsee/rca-agent/internal/publisher"
	"github.com/farhaan-shamsee/rca-agent/internal/rca"
	"github.com/farhaan-shamsee/rca-agent/internal/watcher"
)

var watchCmd = &cobra.Command{
	Use:   "watch",
	Short: "Watch Kubernetes events and auto-generate RCAs when fixes are detected",
	Long: `watch runs as a long-lived process that monitors Kubernetes Warning events
in real time using informers. When warning events for a workload subside (indicating
a fix was applied), the agent automatically gathers context, generates an RCA via
the configured LLM, and pushes it to a git repository.

This is Phase 3 of the RCA Agent — fully autonomous, no commit-message triggers needed.

The agent:
  1. Watches Warning events cluster-wide (or in a specific namespace)
  2. Groups events by workload (Deployment, StatefulSet, etc.)
  3. Waits for a recovery window (no new warnings for --recovery-delay)
  4. Gathers cluster context (K8s events, ArgoCD sync history)
  5. Generates a structured RCA via LLM
  6. Pushes the RCA to a git repository on a dedicated branch`,
	RunE: runWatch,
}

var (
	flagWatchNamespace      string
	flagWatchKubeconfig     string
	flagWatchCooldown       string
	flagWatchRecoveryDelay  string
	flagWatchBackend        string
	flagWatchEndpoint       string
	flagWatchModel          string
	flagWatchAzureKey       string
	flagWatchAzureVersion   string
	flagWatchCluster        string
	flagWatchSeverity       string
	flagWatchArgoCDServer   string
	flagWatchArgoCDToken    string
	flagWatchArgoCDApp      string
	flagWatchArgoCDInsecure bool
	flagWatchGitLabURL      string
	flagWatchGitLabToken    string
	flagWatchProjectID      string
	flagWatchCommitKeyword  string
	flagWatchCommitWindow   string
	flagWatchRCARepo        string
	flagWatchBranchPrefix   string
	flagWatchSourceRepos    []string
	flagWatchDryRun         bool
)

func init() {
	watchCmd.Flags().StringVarP(&flagWatchNamespace, "namespace", "n", "", "Kubernetes namespace to watch (default: all namespaces)")
	watchCmd.Flags().StringVar(&flagWatchKubeconfig, "kubeconfig", "", "path to kubeconfig file (default: in-cluster or ~/.kube/config)")
	watchCmd.Flags().StringVar(&flagWatchCooldown, "cooldown", "10m", "minimum time between RCAs for the same workload")
	watchCmd.Flags().StringVar(&flagWatchRecoveryDelay, "recovery-delay", "3m", "time with no new warnings before declaring recovery")

	watchCmd.Flags().StringVar(&flagWatchBackend, "backend", "ollama", "LLM backend: ollama or azure")
	watchCmd.Flags().StringVarP(&flagWatchEndpoint, "endpoint", "e", "", "LLM API endpoint URL")
	watchCmd.Flags().StringVarP(&flagWatchModel, "model", "m", "", "model or deployment name")
	watchCmd.Flags().StringVar(&flagWatchAzureKey, "azure-key", "", "Azure OpenAI API key (default: $AZURE_OPENAI_API_KEY)")
	watchCmd.Flags().StringVar(&flagWatchAzureVersion, "azure-api-version", "", "Azure OpenAI API version")

	watchCmd.Flags().StringVarP(&flagWatchCluster, "cluster", "c", "", "cluster name for the RCA")
	watchCmd.Flags().StringVarP(&flagWatchSeverity, "severity", "s", "medium", "default severity: low, medium, high, critical")
	watchCmd.Flags().StringVar(&flagWatchArgoCDServer, "argocd-server", "", "ArgoCD server URL")
	watchCmd.Flags().StringVar(&flagWatchArgoCDToken, "argocd-token", "", "ArgoCD API token (default: $ARGOCD_AUTH_TOKEN)")
	watchCmd.Flags().StringVar(&flagWatchArgoCDApp, "argocd-app", "", "ArgoCD application name filter")
	watchCmd.Flags().BoolVar(&flagWatchArgoCDInsecure, "argocd-insecure", false, "skip TLS verification for ArgoCD")

	watchCmd.Flags().StringVar(&flagWatchGitLabURL, "gitlab-url", "", "GitLab base URL for commit correlation (e.g., https://gitlab.example.com)")
	watchCmd.Flags().StringVar(&flagWatchGitLabToken, "gitlab-token", "", "GitLab PAT (default: $GITLAB_TOKEN)")
	watchCmd.Flags().StringVar(&flagWatchProjectID, "project-id", "", "GitLab project ID or URL-encoded path for commit search")
	watchCmd.Flags().StringVar(&flagWatchCommitKeyword, "commit-keyword", "fix", "keyword to filter commits (default: fix)")
	watchCmd.Flags().StringVar(&flagWatchCommitWindow, "commit-window", "1h", "time window to search for commits before incident recovery")

	watchCmd.Flags().StringVar(&flagWatchRCARepo, "rca-repo", "", "HTTPS URL of the git repo to push RCAs to (required unless --dry-run)")
	watchCmd.Flags().StringVar(&flagWatchBranchPrefix, "branch-prefix", "rca/", "prefix for auto-created RCA branch names")
	watchCmd.Flags().StringSliceVar(&flagWatchSourceRepos, "source-repo", []string{}, "path to source repository for git context (repeatable; default: . in local mode, skipped in cluster mode)")
	watchCmd.Flags().BoolVar(&flagWatchDryRun, "dry-run", false, "print incidents and prompts without calling LLM or publishing")

	rootCmd.AddCommand(watchCmd)
}

func runWatch(cmd *cobra.Command, _ []string) error {
	cooldown, err := time.ParseDuration(flagWatchCooldown)
	if err != nil {
		return fmt.Errorf("invalid --cooldown %q: %w", flagWatchCooldown, err)
	}
	recoveryDelay, err := time.ParseDuration(flagWatchRecoveryDelay)
	if err != nil {
		return fmt.Errorf("invalid --recovery-delay %q: %w", flagWatchRecoveryDelay, err)
	}

	if !flagWatchDryRun && flagWatchRCARepo == "" {
		return fmt.Errorf("--rca-repo is required (unless using --dry-run)")
	}

	ctx := cmd.Context()
	stderr := cmd.ErrOrStderr()

	// Resolve GitLab token from flag or env.
	gitLabToken := flagWatchGitLabToken
	if gitLabToken == "" {
		gitLabToken = os.Getenv("GITLAB_TOKEN")
	}

	// Pre-validate LLM config before starting the watcher.
	if !flagWatchDryRun {
		_, err := newLLMClient(flagWatchBackend, flagWatchEndpoint, flagWatchModel, flagWatchAzureKey, flagWatchAzureVersion)
		if err != nil {
			return fmt.Errorf("LLM config error: %w", err)
		}
	}

	cfg := watcher.Config{
		Kubeconfig:     flagWatchKubeconfig,
		Namespace:      flagWatchNamespace,
		CooldownWindow: cooldown,
		RecoveryDelay:  recoveryDelay,
		SourceRepos:    flagWatchSourceRepos,
		GitLabURL:      flagWatchGitLabURL,
		GitLabToken:    gitLabToken,
		ProjectID:      flagWatchProjectID,
		CommitKeyword:  flagWatchCommitKeyword,
		CommitWindow:   flagWatchCommitWindow,
		OnIncident: func(ctx context.Context, incident watcher.Incident) {
			handleIncident(ctx, stderr, incident)
		},
	}

	watcherSvc, err := watcher.New(cfg)
	if err != nil {
		return fmt.Errorf("create watcher: %w", err)
	}

	fmt.Fprintf(stderr, "Starting autonomous watcher (Phase 3)...\n")
	return watcherSvc.Run(ctx)
}

func handleIncident(ctx context.Context, stderr io.Writer, incident watcher.Incident) {
	fmt.Fprintf(stderr, "\n=== Incident detected: %s (namespace=%s) ===\n", incident.Workload, incident.Namespace)
	fmt.Fprintf(stderr, "Events: %d warning(s), recovered at %s\n", len(incident.Events), incident.RecoveredAt.Format(time.RFC3339))
	fmt.Fprintf(stderr, "Description: %s\n", incident.Description)

	if flagWatchDryRun {
		// In dry-run, gather context and print the prompt.
		contextSections := gatherWatchContext(ctx, stderr, incident)
		prompt := rca.BuildPrompt(rca.GenerateInput{
			Description: incident.Description,
			Cluster:     flagWatchCluster,
			Severity:    flagWatchSeverity,
			Date:        time.Now().Format("2006-01-02"),
			Context:     contextSections,
		})
		fmt.Fprintf(stderr, "\n--- Assembled prompt ---\n%s\n", prompt)
		return
	}

	// Full pipeline: gather → generate → publish.
	contextSections := gatherWatchContext(ctx, stderr, incident)

	llmClient, err := newLLMClient(flagWatchBackend, flagWatchEndpoint, flagWatchModel, flagWatchAzureKey, flagWatchAzureVersion)
	if err != nil {
		fmt.Fprintf(stderr, "Warning: LLM client error: %v — skipping\n", err)
		return
	}

	gen := rca.NewGenerator(llmClient)
	fmt.Fprintf(stderr, "Generating RCA (backend=%s)...\n", flagWatchBackend)

	result, err := gen.Generate(ctx, rca.GenerateInput{
		Description: incident.Description,
		Cluster:     flagWatchCluster,
		Severity:    flagWatchSeverity,
		Date:        time.Now().Format("2006-01-02"),
		Context:     contextSections,
	})
	if err != nil {
		fmt.Fprintf(stderr, "Warning: RCA generation failed: %v — skipping\n", err)
		return
	}

	// Resolve token for git operations.
	token := os.Getenv("GITLAB_TOKEN")

	repoDir, cleanup, err := cloneRepo(ctx, flagWatchRCARepo, token)
	if err != nil {
		fmt.Fprintf(stderr, "Warning: clone failed: %v — skipping\n", err)
		return
	}
	defer cleanup()

	slug := watchSlugify(incident.Workload)
	outFile := filepath.Join(repoDir, "rca", fmt.Sprintf("%s-%s.md",
		time.Now().Format("2006-01-02"), slug))
	if err := os.MkdirAll(filepath.Dir(outFile), 0755); err != nil {
		fmt.Fprintf(stderr, "Warning: create dir failed: %v — skipping\n", err)
		return
	}
	if err := os.WriteFile(outFile, []byte(result+"\n"), 0644); err != nil {
		fmt.Fprintf(stderr, "Warning: write file failed: %v — skipping\n", err)
		return
	}

	pub := publisher.NewGitPublisher(repoDir, flagWatchBranchPrefix)
	shortID := fmt.Sprintf("%x", time.Now().UnixNano()%0xFFFFFF)
	branch, err := pub.Publish(ctx, outFile, incident.Description, shortID)
	if err != nil {
		fmt.Fprintf(stderr, "Warning: publish failed: %v — skipping\n", err)
		return
	}
	fmt.Fprintf(stderr, "RCA pushed to branch: %s\n", branch)
}

func gatherWatchContext(ctx context.Context, stderr io.Writer, incident watcher.Incident) []rca.ContextSection {
	var contextSections []rca.ContextSection

	// Add the incident events as a context section directly.
	var eventLines []string
	for _, e := range incident.Events {
		ts := e.LastTimestamp.Format(time.RFC3339)
		eventLines = append(eventLines, fmt.Sprintf("%s  %s/%s  %s: %s",
			ts, e.InvolvedObject.Namespace, e.InvolvedObject.Name, e.Reason, e.Message))
	}
	contextSections = append(contextSections, rca.ContextSection{
		Source: "Watched Warning Events",
		Data:   strings.Join(eventLines, "\n"),
	})

	// Gather additional context (fresh K8s events snapshot, ArgoCD, git).
	gatherers := []gather.Gatherer{
		gather.NewK8sGatherer(flagWatchKubeconfig, incident.Namespace, 30*time.Minute),
	}

	// Add git gatherers for source repositories.
	sourceRepos := flagWatchSourceRepos
	if len(sourceRepos) == 0 {
		// Default behavior: use . in local mode, warn in cluster mode.
		// In-cluster is indicated by kubeconfig being empty and no home kubeconfig.
		isInCluster := flagWatchKubeconfig == ""
		if !isInCluster {
			sourceRepos = []string{"."}
		} else {
			fmt.Fprintln(stderr, "Info: no --source-repo provided and running in-cluster mode; git context will be skipped")
		}
	}

	for _, repoPath := range sourceRepos {
		gatherers = append(gatherers, gather.NewGitGatherer(repoPath, 30*time.Minute))
	}
	if flagWatchArgoCDServer != "" {
		argoToken := flagWatchArgoCDToken
		if argoToken == "" {
			argoToken = os.Getenv("ARGOCD_AUTH_TOKEN")
		}
		if argoToken != "" {
			gatherers = append(gatherers, gather.NewArgoCDGatherer(
				flagWatchArgoCDServer, argoToken, flagWatchArgoCDApp, 30*time.Minute, flagWatchArgoCDInsecure))
		}
	}

	fmt.Fprintln(stderr, "Gathering additional context...")
	for _, r := range gather.GatherAll(ctx, stderr, gatherers...) {
		contextSections = append(contextSections, rca.ContextSection{Source: r.Source, Data: r.Data})
	}

	// Auto-correlate commits from GitLab if configured.
	if flagWatchGitLabURL != "" && flagWatchProjectID != "" {
		glClient := gitpoll.NewGitLabClient(flagWatchGitLabURL, os.Getenv("GITLAB_TOKEN"))
		if glClient == nil || os.Getenv("GITLAB_TOKEN") == "" {
			fmt.Fprintf(stderr, "Info: GitLab token not set; skipping commit correlation\n")
		} else {
			// Parse commit window (e.g., "1h").
			commitWindow, err := time.ParseDuration(flagWatchCommitWindow)
			if err != nil {
				fmt.Fprintf(stderr, "Warning: invalid --commit-window %q: %v\n", flagWatchCommitWindow, err)
			} else {
				// Search for commits within the window before incident recovery.
				commits, err := glClient.FetchCommits(ctx, flagWatchProjectID, "main", commitWindow, flagWatchCommitKeyword)
				if err != nil {
					fmt.Fprintf(stderr, "Warning: commit search failed: %v\n", err)
				} else if len(commits) > 0 {
					var commitLines []string
					for _, c := range commits {
						commitLines = append(commitLines, fmt.Sprintf("[%s] %s — %s (%s)", 
							c.ID[:7], c.Message, c.AuthorName, c.AuthoredDate))
					}
					contextSections = append(contextSections, rca.ContextSection{
						Source: "GitLab Commits (Correlated)",
						Data:   strings.Join(commitLines, "\n"),
					})
					fmt.Fprintf(stderr, "Found %d matching commits from GitLab\n", len(commits))
				}
			}
		}
	}

	return contextSections
}

func watchSlugify(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	result := strings.Trim(b.String(), "-")
	for strings.Contains(result, "--") {
		result = strings.ReplaceAll(result, "--", "-")
	}
	if len(result) > 40 {
		result = result[:40]
	}
	return result
}
