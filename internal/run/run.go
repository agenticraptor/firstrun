// Package run executes commands on the user's behalf — but only after firstrun
// has shown a preview and the user has confirmed. It can run a command for real
// (inheriting the terminal), run it under the live syscall tracer in Block mode
// for a safe preview, or surface a command's own native "dry-run" flag.
package run

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"time"

	"github.com/agenticraptor/firstrun/internal/catalog"
	"github.com/agenticraptor/firstrun/internal/trace"
)

// Options configures how a command runs.
type Options struct {
	Dir     string
	Env     []string
	Timeout time.Duration
	Stdout  *os.File // nil = the current terminal
	Stderr  *os.File // nil = the current terminal
}

// Real executes argv for real, wiring the command to the current terminal, and
// returns its exit code.
func Real(ctx context.Context, argv []string, opts Options) (int, error) {
	if len(argv) == 0 {
		return 1, errors.New("run: empty command")
	}
	if opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, opts.Timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Dir = opts.Dir
	if opts.Env != nil {
		cmd.Env = opts.Env
	}
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), nil
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}

// Preview runs argv under the syscall tracer in Block mode — the command
// executes but every state-changing syscall is neutralized, so it cannot touch
// the machine. Returns trace.ErrUnsupported where live tracing is unavailable.
//
// Under neutralization a command's own output is misleading (it sees its
// changes "fail"), so by default Preview discards it and lets firstrun's
// structured trace speak instead. Set Stdout/Stderr to override.
func Preview(ctx context.Context, argv []string, opts Options) (*trace.Result, error) {
	out, errOut := opts.Stdout, opts.Stderr
	if out == nil || errOut == nil {
		if devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0); err == nil {
			defer func() { _ = devnull.Close() }()
			if out == nil {
				out = devnull
			}
			if errOut == nil {
				errOut = devnull
			}
		}
	}
	return trace.Run(ctx, argv, trace.Options{
		Mode:    trace.Block,
		Dir:     opts.Dir,
		Env:     opts.Env,
		Timeout: opts.Timeout,
		Stdout:  out,
		Stderr:  errOut,
	})
}

// Observe runs argv for real under the tracer, recording (but not blocking)
// what it does.
func Observe(ctx context.Context, argv []string, opts Options) (*trace.Result, error) {
	return trace.Run(ctx, argv, trace.Options{
		Mode:    trace.Observe,
		Dir:     opts.Dir,
		Env:     opts.Env,
		Timeout: opts.Timeout,
		Stdin:   os.Stdin,
	})
}

// NativeDryRun returns argv adjusted to use the program's own dry-run flag, and
// whether the program is known to have one. firstrun can offer this as an
// alternative to its tracer-based preview.
func NativeDryRun(argv []string) ([]string, bool) {
	if len(argv) == 0 {
		return nil, false
	}
	flag, ok := catalog.DryRunFlag(argv[0])
	if !ok {
		return nil, false
	}
	for _, a := range argv {
		if a == flag {
			return argv, true // already present
		}
	}
	out := append([]string(nil), argv...)
	return append(out, flag), true
}

// TraceAvailable reports whether live syscall tracing works on this build.
func TraceAvailable() bool {
	return trace.Capabilities().Live
}
