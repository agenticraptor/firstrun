package trace

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/agenticraptor/firstrun/internal/effect"
)

func devnull(t *testing.T) *os.File {
	t.Helper()
	f, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("open /dev/null: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

func TestCapabilitiesLive(t *testing.T) {
	if !Capabilities().Live {
		t.Fatal("expected live tracing on linux/amd64")
	}
}

// TestBlockModePreventsDestruction is the core safety guarantee: in Block mode
// a command that deletes a file and creates another must do neither, while
// firstrun still records that it tried.
func TestBlockModePreventsDestruction(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(victim, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}
	created := filepath.Join(dir, "new.txt")

	script := fmt.Sprintf("rm -f %q; : > %q", victim, created)
	res, err := Run(context.Background(), []string{"sh", "-c", script}, Options{
		Mode:    Block,
		Timeout: 10 * time.Second,
		Stdout:  devnull(t),
		Stderr:  devnull(t),
	})
	if err != nil {
		t.Fatalf("trace: %v", err)
	}

	if _, err := os.Stat(victim); err != nil {
		t.Fatalf("BLOCK MODE FAILED: the victim file was deleted: %v", err)
	}
	if _, err := os.Stat(created); err == nil {
		t.Fatal("BLOCK MODE FAILED: a new file was actually created")
	}

	var sawDelete, sawWrite bool
	for _, e := range res.Blocked() {
		if e.Op == effect.DeleteFile && filepath.Base(e.Target) == "keep.txt" {
			sawDelete = true
		}
		if (e.Op == effect.WriteFile || e.Op == effect.CreateFile) && filepath.Base(e.Target) == "new.txt" {
			sawWrite = true
		}
	}
	if !sawDelete {
		t.Errorf("expected a blocked delete of keep.txt; events: %+v", res.Events)
	}
	if !sawWrite {
		t.Errorf("expected a blocked write/create of new.txt; events: %+v", res.Events)
	}
}

// TestObserveModeRunsForReal confirms that Observe mode lets the command
// actually execute.
func TestObserveModeRunsForReal(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out.txt")
	script := fmt.Sprintf("printf hello > %q", out)
	res, err := Run(context.Background(), []string{"sh", "-c", script}, Options{
		Mode:    Observe,
		Timeout: 10 * time.Second,
		Stdout:  devnull(t),
		Stderr:  devnull(t),
	})
	if err != nil {
		t.Fatalf("trace: %v", err)
	}
	if !res.Ran || res.ExitCode != 0 {
		t.Fatalf("expected a clean run, got ran=%v exit=%d note=%q", res.Ran, res.ExitCode, res.Note)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("observe mode should have created the file: %v", err)
	}
	if string(b) != "hello" {
		t.Fatalf("file content = %q, want %q", string(b), "hello")
	}
}

// TestBlockModeNeutralizesFchmod closes a subtle hole: a program can open a
// file read-only (which we allow) and still change its permissions with
// fchmod() on that descriptor. Block mode must neutralize that too.
func TestBlockModeNeutralizesFchmod(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	dir := t.TempDir()
	f := filepath.Join(dir, "perm.txt")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(f)
	if err != nil {
		t.Fatal(err)
	}

	script := fmt.Sprintf("import os; fd=os.open(%q, os.O_RDONLY); os.fchmod(fd, 0o777)", f)
	res, err := Run(context.Background(), []string{"python3", "-c", script}, Options{
		Mode: Block, Timeout: 15 * time.Second, Stdout: devnull(t), Stderr: devnull(t),
	})
	if err != nil {
		t.Fatalf("trace: %v", err)
	}

	after, err := os.Stat(f)
	if err != nil {
		t.Fatal(err)
	}
	if before.Mode() != after.Mode() {
		t.Fatalf("fchmod LEAKED THROUGH: mode changed %v -> %v", before.Mode(), after.Mode())
	}
	var sawChmod bool
	for _, e := range res.Blocked() {
		if e.Op == effect.Chmod {
			sawChmod = true
		}
	}
	if !sawChmod {
		t.Errorf("expected a blocked fchmod event, got %+v", res.Events)
	}
}

// TestExecEventsRecorded confirms child execs are followed and recorded. We
// invoke an external program (not a shell builtin) so a real execve happens.
func TestExecEventsRecorded(t *testing.T) {
	res, err := Run(context.Background(), []string{"sh", "-c", "uname -s"}, Options{
		Mode:    Block,
		Timeout: 10 * time.Second,
		Stdout:  devnull(t),
		Stderr:  devnull(t),
	})
	if err != nil {
		t.Fatalf("trace: %v", err)
	}
	var sawExec bool
	for _, e := range res.Events {
		if e.Op == effect.Exec {
			sawExec = true
		}
	}
	if !sawExec {
		t.Errorf("expected at least one exec event, got %+v", res.Events)
	}
}
