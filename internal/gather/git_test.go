package gather

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGitGatherer(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}

	t.Run("collects recent commits", func(t *testing.T) {
		dir := initTestRepo(t)
		addTestCommit(t, dir, "fix: resolve IAM binding")
		addTestCommit(t, dir, "feat: add new RGD")

		g := NewGitGatherer(dir, 1*time.Hour)
		r, err := g.Gather(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if r.Source != "Recent Git Commits" {
			t.Errorf("source = %q, want %q", r.Source, "Recent Git Commits")
		}
		if !strings.Contains(r.Data, "fix: resolve IAM binding") {
			t.Errorf("data missing first commit: %s", r.Data)
		}
		if !strings.Contains(r.Data, "feat: add new RGD") {
			t.Errorf("data missing second commit: %s", r.Data)
		}
	})

	t.Run("no commits in window returns empty", func(t *testing.T) {
		dir := initTestRepo(t)
		addOldCommit(t, dir, "old commit", "2020-01-01T00:00:00")

		g := NewGitGatherer(dir, 1*time.Hour)
		r, err := g.Gather(context.Background())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if r.Data != "" {
			t.Errorf("expected empty data, got %q", r.Data)
		}
	})

	t.Run("invalid repo path returns error", func(t *testing.T) {
		g := NewGitGatherer("/nonexistent/path", 1*time.Hour)
		_, err := g.Gather(context.Background())
		if err == nil {
			t.Fatal("expected error for invalid path")
		}
	})

	t.Run("default repo path is dot", func(t *testing.T) {
		g := NewGitGatherer("", 1*time.Hour)
		if g.repoPath != "." {
			t.Errorf("repoPath = %q, want %q", g.repoPath, ".")
		}
	})
}

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	run(t, dir, "git", "init")
	run(t, dir, "git", "config", "user.email", "test@test.com")
	run(t, dir, "git", "config", "user.name", "Test")

	return dir
}

func addTestCommit(t *testing.T, dir, msg string) {
	t.Helper()
	f := filepath.Join(dir, msg+".txt")
	if err := os.WriteFile(f, []byte(msg), 0644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "git", "add", ".")
	run(t, dir, "git", "commit", "-m", msg)
}

func addOldCommit(t *testing.T, dir, msg, date string) {
	t.Helper()
	f := filepath.Join(dir, msg+".txt")
	if err := os.WriteFile(f, []byte(msg), 0644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "git", "add", ".")
	cmd := exec.Command("git", "commit", "-m", msg)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_DATE="+date,
		"GIT_COMMITTER_DATE="+date,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git commit failed: %v\n%s", err, out)
	}
}

func run(t *testing.T, dir string, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v failed: %v\n%s", name, args, err, out)
	}
}
