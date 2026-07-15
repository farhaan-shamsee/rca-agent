package publisher

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitPublisher_Publish(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not found in PATH")
	}

	t.Run("creates branch commits and returns to original", func(t *testing.T) {
		remote, local := setupRepoWithRemote(t)
		_ = remote

		rcaFile := filepath.Join(local, "rca", "test-rca.md")
		os.MkdirAll(filepath.Dir(rcaFile), 0755)
		os.WriteFile(rcaFile, []byte("# RCA: test"), 0644)

		p := NewGitPublisher(local, "rca/")
		branch, err := p.Publish(context.Background(), "rca/test-rca.md", "fixed broken deployment image tag", "abc1234")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if !strings.HasPrefix(branch, "rca/") {
			t.Errorf("branch %q should start with rca/", branch)
		}
		if !strings.Contains(branch, "fixed-broken-deployment") {
			t.Errorf("branch %q should contain slugified description", branch)
		}
		if !strings.Contains(branch, "abc1234") {
			t.Errorf("branch %q should contain commit SHA", branch)
		}

		currentBranch := gitOut(t, local, "rev-parse", "--abbrev-ref", "HEAD")
		if strings.TrimSpace(currentBranch) != "main" {
			t.Errorf("should be back on main, got %q", currentBranch)
		}

		remoteBranches := gitOut(t, remote, "branch")
		if !strings.Contains(remoteBranches, branch) {
			t.Errorf("remote should have branch %q, got: %s", branch, remoteBranches)
		}
	})

	t.Run("commit message follows convention", func(t *testing.T) {
		_, local := setupRepoWithRemote(t)

		rcaFile := filepath.Join(local, "rca.md")
		os.WriteFile(rcaFile, []byte("# RCA"), 0644)

		p := NewGitPublisher(local, "rca/")
		_, err := p.Publish(context.Background(), "rca.md", "fixed node scaling issue", "")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		log := gitOut(t, local, "log", "--oneline", "-1", branchDatePrefix()+"-fixed-node-scaling-issue")
		if !strings.Contains(log, "docs(rca): fixed node scaling issue") {
			t.Errorf("commit message should follow convention, got: %s", log)
		}
	})

	t.Run("fails on non-git directory", func(t *testing.T) {
		dir := t.TempDir()

		p := NewGitPublisher(dir, "rca/")
		_, err := p.Publish(context.Background(), "rca.md", "test", "")
		if err == nil {
			t.Fatal("expected error for non-git directory")
		}
	})
}

func TestBranchName(t *testing.T) {
	p := NewGitPublisher(".", "rca/")
	name := p.branchName("Fixed broken deployment image tag!!!", "")

	if !strings.HasPrefix(name, "rca/") {
		t.Errorf("branch %q should start with rca/", name)
	}
	if strings.Contains(name, " ") || strings.Contains(name, "!") {
		t.Errorf("branch %q should not contain spaces or special chars", name)
	}
}

func TestTruncate(t *testing.T) {
	tests := []struct {
		input string
		max   int
		want  string
	}{
		{"hello", 10, "hello"},
		{"hello world", 5, "hello"},
		{"", 5, ""},
	}
	for _, tt := range tests {
		if got := truncate(tt.input, tt.max); got != tt.want {
			t.Errorf("truncate(%q, %d) = %q, want %q", tt.input, tt.max, got, tt.want)
		}
	}
}

func setupRepoWithRemote(t *testing.T) (remotePath, localPath string) {
	t.Helper()

	remote := t.TempDir()
	run(t, remote, "git", "init", "--bare")

	local := t.TempDir()
	run(t, local, "git", "init")
	run(t, local, "git", "config", "user.email", "test@test.com")
	run(t, local, "git", "config", "user.name", "Test")

	f := filepath.Join(local, "init.txt")
	os.WriteFile(f, []byte("init"), 0644)
	run(t, local, "git", "add", ".")
	run(t, local, "git", "commit", "-m", "initial commit")
	run(t, local, "git", "branch", "-M", "main")
	run(t, local, "git", "remote", "add", "origin", remote)
	run(t, local, "git", "push", "-u", "origin", "main")

	return remote, local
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

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return string(out)
}

func branchDatePrefix() string {
	p := NewGitPublisher(".", "rca/")
	name := p.branchName("x", "")
	return strings.TrimSuffix(name, "-x")
}
