package cmd

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/farhaan-shamsee/rca-agent/internal/gather"
	"github.com/farhaan-shamsee/rca-agent/internal/gitpoll"
	"github.com/farhaan-shamsee/rca-agent/internal/publisher"
	"github.com/farhaan-shamsee/rca-agent/internal/rca"
)

var pollCmd = &cobra.Command{
	Use:   "poll",
	Short: "Poll a GitLab repo for fix commits and generate RCAs automatically",
	Long: `poll checks a GitLab repository for recent commits whose messages
contain a keyword (default: "fix") and generates an RCA for each match.

Designed to run as a Kubernetes Job triggered by Argo Events on a schedule.
Exits cleanly with no output if no matching commits are found.`,
	RunE: runPoll,
}

var (
	flagPollGitLabURL      string
	flagPollToken          string
	flagPollProjectID      string
	flagPollBranch         string
	flagPollKeyword        string
	flagPollSince          string
	flagPollBackend        string
	flagPollEndpoint       string
	flagPollModel          string
	flagPollAzureKey       string
	flagPollAzureVersion   string
	flagPollCluster        string
	flagPollSeverity       string
	flagPollNamespace      string
	flagPollKubeconfig     string
	flagPollArgoCDServer   string
	flagPollArgoCDToken    string
	flagPollArgoCDApp      string
	flagPollArgoCDInsecure bool
	flagPollRCARepo        string
	flagPollBranchPrefix   string
	flagPollDryRun         bool
)

func init() {
	pollCmd.Flags().StringVar(&flagPollGitLabURL, "gitlab-url", "", "GitLab base URL (e.g., https://gitlab.example.com)")
	pollCmd.Flags().StringVar(&flagPollToken, "gitlab-token", "", "GitLab PAT (default: $GITLAB_TOKEN)")
	pollCmd.Flags().StringVar(&flagPollProjectID, "project-id", "", "GitLab project ID or URL-encoded path")
	pollCmd.Flags().StringVar(&flagPollBranch, "branch", "main", "branch to poll for commits")
	pollCmd.Flags().StringVar(&flagPollKeyword, "keyword", "fix", "keyword to match in commit messages (case-insensitive)")
	pollCmd.Flags().StringVar(&flagPollSince, "since", "5m", "how far back to check for commits (e.g., 5m, 10m)")

	pollCmd.Flags().StringVar(&flagPollBackend, "backend", "ollama", "LLM backend: ollama or azure")
	pollCmd.Flags().StringVarP(&flagPollEndpoint, "endpoint", "e", "", "LLM API endpoint URL")
	pollCmd.Flags().StringVarP(&flagPollModel, "model", "m", "", "model or deployment name")
	pollCmd.Flags().StringVar(&flagPollAzureKey, "azure-key", "", "Azure OpenAI API key (default: $AZURE_OPENAI_API_KEY)")
	pollCmd.Flags().StringVar(&flagPollAzureVersion, "azure-api-version", "", "Azure OpenAI API version")

	pollCmd.Flags().StringVarP(&flagPollCluster, "cluster", "c", "", "cluster name for the RCA")
	pollCmd.Flags().StringVarP(&flagPollSeverity, "severity", "s", "medium", "severity: low, medium, high, critical")
	pollCmd.Flags().StringVarP(&flagPollNamespace, "namespace", "n", "", "Kubernetes namespace filter for events")
	pollCmd.Flags().StringVar(&flagPollKubeconfig, "kubeconfig", "", "path to kubeconfig (default: in-cluster)")
	pollCmd.Flags().StringVar(&flagPollArgoCDServer, "argocd-server", "", "ArgoCD server URL")
	pollCmd.Flags().StringVar(&flagPollArgoCDToken, "argocd-token", "", "ArgoCD API token (default: $ARGOCD_AUTH_TOKEN)")
	pollCmd.Flags().StringVar(&flagPollArgoCDApp, "argocd-app", "", "ArgoCD application name filter")
	pollCmd.Flags().BoolVar(&flagPollArgoCDInsecure, "argocd-insecure", false, "skip TLS verification for ArgoCD")

	pollCmd.Flags().StringVar(&flagPollRCARepo, "rca-repo", "", "HTTPS URL of the git repo to push RCAs to (required)")
	pollCmd.Flags().StringVar(&flagPollBranchPrefix, "branch-prefix", "rca/", "prefix for auto-created RCA branch names")
	pollCmd.Flags().BoolVar(&flagPollDryRun, "dry-run", false, "print assembled prompts without calling the LLM or publishing")

	_ = pollCmd.MarkFlagRequired("gitlab-url")
	_ = pollCmd.MarkFlagRequired("project-id")

	rootCmd.AddCommand(pollCmd)
}

func runPoll(cmd *cobra.Command, _ []string) error {
	token := flagPollToken
	if token == "" {
		token = os.Getenv("GITLAB_TOKEN")
	}
	if token == "" {
		return fmt.Errorf("GitLab token required: use --gitlab-token or $GITLAB_TOKEN")
	}

	since, err := time.ParseDuration(flagPollSince)
	if err != nil {
		return fmt.Errorf("invalid --since %q: %w", flagPollSince, err)
	}

	ctx := cmd.Context()
	stderr := cmd.ErrOrStderr()

	fmt.Fprintf(stderr, "Polling %s (project=%s, branch=%s, keyword=%q, since=%s)...\n",
		flagPollGitLabURL, flagPollProjectID, flagPollBranch, flagPollKeyword, flagPollSince)

	glClient := gitpoll.NewGitLabClient(flagPollGitLabURL, token)
	commits, err := glClient.FetchCommits(ctx, flagPollProjectID, flagPollBranch, since, flagPollKeyword)
	if err != nil {
		return fmt.Errorf("fetch commits: %w", err)
	}

	if len(commits) == 0 {
		fmt.Fprintln(stderr, "No matching commits found — nothing to do.")
		return nil
	}

	fmt.Fprintf(stderr, "Found %d matching commit(s), generating RCAs...\n", len(commits))

	if flagPollDryRun {
		for _, cm := range commits {
			description := strings.TrimSpace(cm.Message)
			fmt.Fprintf(stderr, "\n--- Commit %s: %q ---\n", cm.ID[:7], description)

			var contextSections []rca.ContextSection
			gatherers := []gather.Gatherer{
				gather.NewK8sGatherer(flagPollKubeconfig, flagPollNamespace, since),
			}
			if flagPollArgoCDServer != "" {
				argoToken := flagPollArgoCDToken
				if argoToken == "" {
					argoToken = os.Getenv("ARGOCD_AUTH_TOKEN")
				}
				if argoToken != "" {
					gatherers = append(gatherers, gather.NewArgoCDGatherer(
						flagPollArgoCDServer, argoToken, flagPollArgoCDApp, since, flagPollArgoCDInsecure))
				}
			}
			fmt.Fprintln(stderr, "Gathering context...")
			for _, r := range gather.GatherAll(ctx, stderr, gatherers...) {
				contextSections = append(contextSections, rca.ContextSection{Source: r.Source, Data: r.Data})
			}

			prompt := rca.BuildPrompt(rca.GenerateInput{
				Description: description,
				Cluster:     flagPollCluster,
				Severity:    flagPollSeverity,
				Date:        time.Now().Format("2006-01-02"),
				Context:     contextSections,
			})
			fmt.Fprintln(cmd.OutOrStdout(), prompt)
		}
		return nil
	}

	if flagPollRCARepo == "" {
		return fmt.Errorf("--rca-repo is required (unless using --dry-run)")
	}

	llmClient, err := newLLMClient(flagPollBackend, flagPollEndpoint, flagPollModel, flagPollAzureKey, flagPollAzureVersion)
	if err != nil {
		return err
	}
	gen := rca.NewGenerator(llmClient)

	repoDir, cleanup, err := cloneRepo(ctx, flagPollRCARepo, token)
	if err != nil {
		return fmt.Errorf("clone rca repo: %w", err)
	}
	defer cleanup()

	pub := publisher.NewGitPublisher(repoDir, flagPollBranchPrefix)

	for _, cm := range commits {
		description := strings.TrimSpace(cm.Message)
		fmt.Fprintf(stderr, "\n--- Commit %s: %q ---\n", cm.ID[:7], description)

		var contextSections []rca.ContextSection
		gatherers := []gather.Gatherer{
			gather.NewK8sGatherer(flagPollKubeconfig, flagPollNamespace, since),
		}
		if flagPollArgoCDServer != "" {
			argoToken := flagPollArgoCDToken
			if argoToken == "" {
				argoToken = os.Getenv("ARGOCD_AUTH_TOKEN")
			}
			if argoToken != "" {
				gatherers = append(gatherers, gather.NewArgoCDGatherer(
					flagPollArgoCDServer, argoToken, flagPollArgoCDApp, since, flagPollArgoCDInsecure))
			}
		}
		fmt.Fprintln(stderr, "Gathering context...")
		for _, r := range gather.GatherAll(ctx, stderr, gatherers...) {
			contextSections = append(contextSections, rca.ContextSection{Source: r.Source, Data: r.Data})
		}

		fmt.Fprintf(stderr, "Generating RCA (backend=%s)...\n", flagPollBackend)
		result, err := gen.Generate(ctx, rca.GenerateInput{
			Description: description,
			Cluster:     flagPollCluster,
			Severity:    flagPollSeverity,
			Date:        time.Now().Format("2006-01-02"),
			Context:     contextSections,
		})
		if err != nil {
			fmt.Fprintf(stderr, "Warning: generation failed for %s: %v — skipping\n", cm.ID[:7], err)
			continue
		}

		outFile := filepath.Join(repoDir, "rca", fmt.Sprintf("%s-%s.md",
			time.Now().Format("2006-01-02"), pollSlugify(description)))
		if err := os.MkdirAll(filepath.Dir(outFile), 0755); err != nil {
			return fmt.Errorf("create rca dir: %w", err)
		}
		if err := os.WriteFile(outFile, []byte(result+"\n"), 0644); err != nil {
			return fmt.Errorf("write rca file: %w", err)
		}

		branch, err := pub.Publish(ctx, outFile, description, cm.ID[:7])
		if err != nil {
			fmt.Fprintf(stderr, "Warning: publish failed for %s: %v — skipping\n", cm.ID[:7], err)
			continue
		}
		fmt.Fprintf(stderr, "RCA pushed to branch: %s\n", branch)
	}

	return nil
}

// cloneRepo clones repoURL (with token injected) into a temp dir.
func cloneRepo(ctx context.Context, repoURL, token string) (dir string, cleanup func(), err error) {
	authedURL, err := injectToken(repoURL, token)
	if err != nil {
		return "", nil, err
	}

	dir, err = os.MkdirTemp("", "rca-repo-*")
	if err != nil {
		return "", nil, fmt.Errorf("create temp dir: %w", err)
	}
	cleanup = func() { os.RemoveAll(dir) }

	cmd := exec.CommandContext(ctx, "git", "clone", authedURL, dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("git clone failed: %w\n%s", err, out)
	}
	return dir, cleanup, nil
}

func injectToken(repoURL, token string) (string, error) {
	u, err := url.Parse(repoURL)
	if err != nil {
		return "", fmt.Errorf("parse repo URL: %w", err)
	}
	u.User = url.UserPassword("oauth2", token)
	return u.String(), nil
}

func pollSlugify(s string) string {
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
