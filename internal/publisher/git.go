package publisher

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var nonAlphanumeric = regexp.MustCompile(`[^a-z0-9]+`)

// GitPublisher creates a branch, commits an RCA file, and pushes to remote.
type GitPublisher struct {
	repoPath     string
	branchPrefix string
}

// NewGitPublisher creates a GitPublisher for the given repo path and branch prefix.
func NewGitPublisher(repoPath, branchPrefix string) *GitPublisher {
	if repoPath == "" {
		repoPath = "."
	}
	if branchPrefix == "" {
		branchPrefix = "rca/"
	}
	return &GitPublisher{repoPath: repoPath, branchPrefix: branchPrefix}
}

// Publish creates a branch, commits the file, pushes, and returns to the original branch.
// sha is the short commit SHA to include in the branch name (pass "" to omit).
func (p *GitPublisher) Publish(ctx context.Context, filePath, description, sha string) (string, error) {
	branch := p.branchName(description, sha)

	origBranch, err := p.git(ctx, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", fmt.Errorf("get current branch: %w", err)
	}
	origBranch = strings.TrimSpace(origBranch)

	if _, err := p.git(ctx, "checkout", "-b", branch); err != nil {
		return "", fmt.Errorf("create branch %q: %w", branch, err)
	}

	defer func() {
		p.git(ctx, "checkout", origBranch)
	}()

	if _, err := p.git(ctx, "add", filePath); err != nil {
		return "", fmt.Errorf("stage file: %w", err)
	}

	commitMsg := fmt.Sprintf("docs(rca): %s", truncate(description, 72))
	if _, err := p.git(ctx, "commit", "-m", commitMsg); err != nil {
		return "", fmt.Errorf("commit: %w", err)
	}

	if _, err := p.git(ctx, "push", "-u", "origin", branch); err != nil {
		return "", fmt.Errorf("push branch %q: %w", branch, err)
	}

	return branch, nil
}

func (p *GitPublisher) git(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", p.repoPath}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %s: %w", args[0], strings.TrimSpace(string(out)), err)
	}
	return string(out), nil
}

func (p *GitPublisher) branchName(description, sha string) string {
	date := time.Now().Format("2006-01-02")
	slug := strings.ToLower(description)
	slug = nonAlphanumeric.ReplaceAllString(slug, "-")
	slug = strings.Trim(slug, "-")
	slug = truncate(slug, 40)
	name := p.branchPrefix + date + "-" + slug
	if sha != "" {
		name += "-" + sha
	}
	return name
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
