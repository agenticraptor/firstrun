// Package trace runs a command under a syscall tracer so firstrun can show you
// exactly what it does at the system-call level. In its default Block mode it
// lets read-only and harmless syscalls through but neutralizes every
// state-changing one (file writes, deletes, renames, chmod/chown, network
// connections, signals, privilege changes) — so the command really runs, you
// see precisely what it *would* have done, and nothing actually touches your
// machine. In Observe mode it runs for real and just records.
//
// Live tracing is implemented with ptrace on linux/amd64. On every other
// platform the tracer reports that it is unavailable and firstrun falls back to
// its always-on static preview.
package trace

import (
	"os"
	"time"

	"github.com/agenticraptor/firstrun/internal/effect"
)

// Mode selects how the tracer treats state-changing syscalls.
type Mode int

const (
	// Block neutralizes mutating syscalls (a safe preview). The command runs
	// but cannot change the system; firstrun records what it attempted.
	Block Mode = iota
	// Observe runs the command for real and records what it did.
	Observe
)

func (m Mode) String() string {
	if m == Observe {
		return "observe"
	}
	return "block"
}

// Event is one recorded syscall of interest.
type Event struct {
	Op      effect.Kind // the category, shared with static analysis
	Target  string      // path, host:port, or program
	Syscall string      // the underlying syscall name, e.g. "unlinkat"
	Blocked bool        // true if the tracer neutralized it (Block mode)
	PID     int
}

// Result is the outcome of a traced run.
type Result struct {
	Mode      Mode
	Events    []Event
	ExitCode  int
	Ran       bool   // whether the top-level command actually executed
	Truncated bool   // true if MaxEvents was hit and recording stopped
	Note      string // e.g. a timeout notice
}

// Blocked returns the subset of events the tracer neutralized.
func (r *Result) Blocked() []Event {
	var out []Event
	for _, e := range r.Events {
		if e.Blocked {
			out = append(out, e)
		}
	}
	return out
}

// Options configures a traced run.
type Options struct {
	Mode      Mode
	Dir       string   // working directory ("" = inherit)
	Env       []string // environment ("" = inherit os.Environ)
	Stdin     *os.File // nil = /dev/null
	Stdout    *os.File // nil = os.Stdout
	Stderr    *os.File // nil = os.Stderr
	Timeout   time.Duration
	MaxEvents int
}

// Capability describes whether live tracing is available on this build.
type Capability struct {
	Live   bool
	Reason string // why live tracing is unavailable, if it is
	OS     string
	Arch   string
}
