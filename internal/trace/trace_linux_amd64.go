package trace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// traceOpts asks the kernel to flag syscall-stops distinctly (TRACESYSGOOD),
// kill tracees if firstrun dies (EXITKILL), and follow forks and execs so a
// shell script's child commands are traced too.
const traceOpts = unix.PTRACE_O_TRACESYSGOOD | unix.PTRACE_O_EXITKILL |
	unix.PTRACE_O_TRACEFORK | unix.PTRACE_O_TRACEVFORK |
	unix.PTRACE_O_TRACECLONE | unix.PTRACE_O_TRACEEXEC

// sentinelENOSYS is the value the x86-64 kernel places in RAX at every
// syscall-entry stop. Seeing it lets us tell entry from exit reliably without
// tracking per-process parity across forks and execs.
var sentinelENOSYS = ^uint64(unix.ENOSYS) + 1 // two's-complement -ENOSYS

// Return values we hand back to a program whose syscall we skipped. For
// "destroyer" syscalls with simple success semantics we fake success (0) so the
// program keeps going and the preview stays complete; for opens and connects we
// return a natural error the program is used to handling.
var (
	negEPERM        = ^uint64(unix.EPERM) + 1
	negECONNREFUSED = ^uint64(unix.ECONNREFUSED) + 1
)

// procState is the per-traced-process bookkeeping we keep.
type procState struct {
	top      bool
	mem      *os.File
	fixup    bool   // the next syscall-exit belongs to a syscall we skipped
	fixupVal uint64 // the value to return for that skipped syscall
}

func (s *procState) memFile(pid int) *os.File {
	if s.mem == nil {
		if f, err := os.OpenFile(fmt.Sprintf("/proc/%d/mem", pid), os.O_RDONLY, 0); err == nil {
			s.mem = f
		}
	}
	return s.mem
}

func (s *procState) close() {
	if s.mem != nil {
		_ = s.mem.Close()
		s.mem = nil
	}
}

// Capabilities reports that live tracing is available on linux/amd64.
func Capabilities() Capability {
	return Capability{Live: true, OS: "linux", Arch: "amd64"}
}

// Run traces argv under ptrace according to opts and returns what it observed.
// All ptrace work happens on a single locked OS thread, as the kernel requires.
func Run(ctx context.Context, argv []string, opts Options) (*Result, error) {
	if len(argv) == 0 {
		return nil, errors.New("trace: empty argv")
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 30 * time.Second
	}
	if opts.MaxEvents <= 0 {
		opts.MaxEvents = 8192
	}
	bin, err := exec.LookPath(argv[0])
	if err != nil {
		return nil, fmt.Errorf("trace: cannot find %q: %w", argv[0], err)
	}

	type outcome struct {
		res *Result
		err error
	}
	ch := make(chan outcome, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		res, err := traceProcess(ctx, bin, argv, opts)
		ch <- outcome{res, err}
	}()
	o := <-ch
	return o.res, o.err
}

func traceProcess(ctx context.Context, bin string, argv []string, opts Options) (*Result, error) {
	res := &Result{Mode: opts.Mode}

	stdin := opts.Stdin
	var closeStdin bool
	if stdin == nil {
		f, err := os.OpenFile(os.DevNull, os.O_RDONLY, 0)
		if err != nil {
			return nil, err
		}
		stdin, closeStdin = f, true
	}
	defer func() {
		if closeStdin {
			_ = stdin.Close()
		}
	}()
	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	env := opts.Env
	if env == nil {
		env = os.Environ()
	}

	pattr := &syscall.ProcAttr{
		Dir:   opts.Dir,
		Env:   env,
		Files: []uintptr{stdin.Fd(), stdout.Fd(), stderr.Fd()},
		Sys:   &syscall.SysProcAttr{Ptrace: true, Setpgid: true},
	}
	pid, err := syscall.ForkExec(bin, argv, pattr)
	if err != nil {
		return nil, fmt.Errorf("trace: fork/exec: %w", err)
	}

	// Consume the initial stop (the child stops at its first execve), then
	// turn on our trace options.
	var ws syscall.WaitStatus
	if _, err := syscall.Wait4(pid, &ws, 0, nil); err != nil {
		return nil, fmt.Errorf("trace: initial wait: %w", err)
	}
	// Suppress core dumps for the traced child (and its children): in Block
	// mode a program may abort when a change is refused, and we don't want it
	// littering core files.
	_ = unix.Prlimit(pid, unix.RLIMIT_CORE, &unix.Rlimit{Cur: 0, Max: 0}, nil)
	if err := unix.PtraceSetOptions(pid, traceOpts); err != nil {
		return res, fmt.Errorf("trace: set options: %w", err)
	}

	// Watchdog: a runaway or input-blocked command must not hang firstrun. It
	// only signals via atomic flags and a kill — it never touches res, so there
	// is no data race with the trace loop below.
	var timedOut, canceled atomic.Bool
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-time.After(opts.Timeout):
			timedOut.Store(true)
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		case <-ctx.Done():
			canceled.Store(true)
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		case <-done:
		}
	}()

	sawAbort := false
	procs := map[int]*procState{pid: {top: true}}
	if err := unix.PtraceSyscall(pid, 0); err != nil {
		return res, err
	}

	for len(procs) > 0 {
		wpid, err := syscall.Wait4(-1, &ws, 0, nil)
		if err != nil {
			if err == syscall.EINTR {
				continue
			}
			if err == syscall.ECHILD {
				break
			}
			return res, err
		}
		st := procs[wpid]
		if st == nil {
			st = &procState{}
			procs[wpid] = st
		}

		switch {
		case ws.Exited():
			if st.top {
				res.ExitCode, res.Ran = ws.ExitStatus(), true
			}
			st.close()
			delete(procs, wpid)
			continue
		case ws.Signaled():
			if st.top {
				res.ExitCode, res.Ran = 128+int(ws.Signal()), true
			}
			if opts.Mode == Block {
				sawAbort = true
			}
			st.close()
			delete(procs, wpid)
			continue
		case !ws.Stopped():
			_ = unix.PtraceSyscall(wpid, 0)
			continue
		}

		switch sig := ws.StopSignal(); {
		case sig == syscall.SIGTRAP|0x80:
			handleSyscall(st, wpid, res, opts)
			_ = unix.PtraceSyscall(wpid, 0)
		case sig == syscall.SIGTRAP && ws.TrapCause() > 0:
			switch ws.TrapCause() {
			case unix.PTRACE_EVENT_FORK, unix.PTRACE_EVENT_VFORK, unix.PTRACE_EVENT_CLONE:
				if npid, err := unix.PtraceGetEventMsg(wpid); err == nil {
					if _, ok := procs[int(npid)]; !ok {
						procs[int(npid)] = &procState{}
					}
				}
			case unix.PTRACE_EVENT_EXEC:
				st.close() // the address space was replaced
			}
			_ = unix.PtraceSyscall(wpid, 0)
		default:
			// A real signal destined for the tracee — forward it (but swallow
			// our own bookkeeping stops).
			deliver := 0
			if sig != syscall.SIGSTOP && sig != syscall.SIGTRAP {
				deliver = int(sig)
			}
			_ = unix.PtraceSyscall(wpid, deliver)
		}
	}

	switch {
	case timedOut.Load():
		res.Note = "stopped after " + opts.Timeout.String() + " timeout"
	case canceled.Load():
		res.Note = "canceled"
	case sawAbort:
		res.Note = "a process stopped early after a blocked operation — expected during a preview"
	}
	return res, nil
}

// handleSyscall inspects a syscall stop. At a syscall-entry it classifies the
// syscall and, in Block mode, neutralizes any state-changing one; at the
// matching exit it substitutes the return value the program should see.
func handleSyscall(st *procState, pid int, res *Result, opts Options) {
	var regs unix.PtraceRegs
	if err := unix.PtraceGetRegs(pid, &regs); err != nil {
		return
	}
	// If we skipped a syscall at its entry, this stop is its exit: substitute
	// the return value the program should see (success or a benign error).
	if st.fixup {
		st.fixup = false
		regs.Rax = st.fixupVal
		_ = unix.PtraceSetRegs(pid, &regs)
		return
	}
	// Otherwise only act at syscall-entry, where RAX holds -ENOSYS on x86-64.
	if regs.Rax != sentinelENOSYS {
		return
	}
	d := classify(st, pid, &regs)

	// Neutralize first — independently of whether we record it — so a mutating
	// syscall is always stopped, even low-value ones we don't clutter the
	// preview with. We redirect to a harmless, side-effect-free syscall (getuid)
	// rather than an invalid number: an invalid number would be rejected by a
	// seccomp filter with SIGSYS, whereas getuid is allowed everywhere and runs
	// nothing destructive. Its result is overwritten at the syscall-exit above.
	if d.mutating && opts.Mode == Block {
		d.ev.Blocked = true
		regs.Orig_rax = uint64(unix.SYS_GETUID)
		_ = unix.PtraceSetRegs(pid, &regs)
		st.fixup, st.fixupVal = true, d.ret
	}

	if !d.record {
		return
	}
	d.ev.PID = pid
	if len(res.Events) >= opts.MaxEvents {
		res.Truncated = true
		return
	}
	res.Events = append(res.Events, d.ev)
}
