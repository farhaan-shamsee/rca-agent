package gather

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Compile-time interface check.
var _ Gatherer = (*GitGatherer)(nil)

// GitGatherer collects recent git commits from a repository.
type GitGatherer struct {
	repoPath string
	since    time.Duration
}

// NewGitGatherer creates a GitGatherer for the given repo path and time window.
func NewGitGatherer(repoPath string, since time.Duration) *GitGatherer {
	if repoPath == "" {
		repoPath = "."
	}
	return &GitGatherer{repoPath: repoPath, since: since}
}

// Gather collects recent git commits.
func (g *GitGatherer) Gather(ctx context.Context) (*Result, error) {
	sinceArg := fmt.Sprintf("--since=%d seconds ago", int(g.since.Seconds()))

	cmd := exec.CommandContext(ctx, "git", "-C", g.repoPath, "log",
		"--oneline", sinceArg, "--format=%h %ai %s")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git log: %w", err)
	}

	data := strings.TrimSpace(string(out))
	if data == "" {
		return &Result{Source: "Recent Git Commits", Data: ""}, nil
	}

	return &Result{Source: "Recent Git Commits", Data: data}, nil
}
