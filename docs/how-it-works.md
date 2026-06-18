# How it works

firstrun has two layers: a **static preview** that works everywhere, and a
**live syscall trace** that runs on linux/amd64. They complement each other —
the static pass tells you what the command *means*, the live pass shows you what
it *does*.

## 1. Static preview (every platform)

```
command text → shell parse → per-command effects → risk flags → Plan → render
```

- **Parsing** (`internal/shell`) uses [`mvdan.cc/sh`](https://github.com/mvdan/sh)
  to turn a command or script into pipelines and commands. It preserves
  redirections (`> file`, `>> file`), logical structure (`&&`, `||`, `;`), and
  marks any word that depends on a variable or command substitution as
  *dynamic* — because firstrun can't know its real value without running the
  shell. When you pass a single program as arguments (`firstrun rm -rf x`), no
  shell parsing happens at all; the argv is used verbatim.
- **Effects** (`internal/effect`) map each command's argv to neutral, predicted
  actions: `rm` deletes its operands, `dd of=…` writes a device, `curl https://…`
  is a network fetch, `chmod 777` is a permission change, an unknown program is
  "executes something firstrun doesn't recognize." Redirections become writes.
- **Risk flags** (`internal/risk`) layer judgment on top: deleting `/`, `~`, or a
  system directory is `high`; `dd` to `/dev/sda` is `high`; a download piped into
  an interpreter (`curl … | bash`) is `high` `remote-code-execution`; `sudo`,
  `chmod 777`, and plain-HTTP fetches are `warn`.

This pass is instant, needs no privileges, and never executes anything.

## 2. Live syscall trace (linux/amd64)

When you choose "preview under the tracer" (or run `explain --trace`), firstrun
executes the command for real — but under a [`ptrace`](https://man7.org/linux/man-pages/man2/ptrace.2.html)
supervisor that stops it at every syscall.

### Following the whole command

firstrun starts the program with `PTRACE_TRACEME` and sets
`PTRACE_O_TRACEFORK | TRACEVFORK | TRACECLONE | TRACEEXEC`, so a shell script's
child commands (`sh` → `rm`, `curl`, `chmod`, …) are traced too. Everything runs
on a single locked OS thread, as ptrace requires, with a watchdog that kills the
process group on timeout.

### Telling entry from exit

At a syscall-stop the tracer must know whether the syscall is about to run
(*entry*) or has just returned (*exit*). On x86-64 the kernel parks `-ENOSYS` in
`RAX` at every syscall-entry, so firstrun uses that as a reliable sentinel — no
fragile per-process bookkeeping that could desync across a fork or exec.

### Neutralizing a change

At a syscall-*entry* that would change state, firstrun:

1. **Records** the intent (which file would be unlinked, which host connected to).
2. **Redirects** the syscall to a harmless, side-effect-free one — `getuid` — by
   overwriting the syscall number. The real `unlink`/`openat`/`connect` never
   runs.
3. At the syscall-*exit*, **substitutes the return value** the program should
   see. For "destroyer" syscalls (`unlink`, `rename`, `mkdir`, `chmod`, …) it
   fakes **success**, so the program believes the change happened and keeps going
   — which is why a `rm -rf dir` preview shows *every* file it would delete, not
   just the first. For write-opens it returns a benign `EPERM`; for `connect`,
   `ECONNREFUSED`.

#### Why redirect instead of "skip"?

The textbook way to cancel a syscall under ptrace is to set its number to `-1`,
which the kernel turns into `-ENOSYS`. That works on a bare machine — but inside
a sandbox with a **seccomp filter**, an out-of-range syscall number is rejected
with a fatal `SIGSYS` ("Bad system call"), killing the program. Redirecting to a
*real, allowed* syscall (`getuid`) sidesteps that entirely and behaves the same
with or without seccomp.

### What gets neutralized

- **Files:** `open`/`openat`/`openat2`/`creat` (for write), `unlink`/`unlinkat`,
  `rename*`, `mkdir*`/`rmdir`, `truncate`/`ftruncate`, `link*`/`symlink*`,
  `mknod*`.
- **Metadata:** `chmod`/`fchmod`/`fchmodat`, `chown`/`lchown`/`fchown`/`fchownat`,
  and — neutralized but not listed, to keep the preview readable — timestamp
  (`utimensat`, …) and extended-attribute (`setxattr`, …) changes. Note the
  fd-based forms (`fchmod`, `fchown`, `ftruncate`): a program can open a file
  read-only and still change it through the descriptor, so those are covered too.
- **Process & system:** `connect`, `kill`/`tkill`/`tgkill`, `ptrace`,
  `mount`/`umount2`, `setuid`/`setgid`, `reboot`, kernel-module loads.
- **Bypass primitives:** `io_uring_setup`/`enter`/`register` (made to look
  unavailable so I/O falls back to the syscalls above, which we watch), `bpf`,
  and `process_vm_writev`.

Read-only opens and ordinary computation run untouched, so the preview reflects
the program's real control flow.

## Limits (read these)

- **Linux/amd64 only for the live trace.** Other platforms automatically fall
  back to the static preview. `firstrun doctor` tells you which you'll get.
- **Some programs abort when a change is refused.** A program that treats a
  failed write as fatal may stop partway through the preview. firstrun notes this
  and shows what it captured up to that point. (Destroyer syscalls fake success
  specifically to avoid this for the common cases.)
- **Dynamic targets.** If a path comes from `$VAR` or `$(…)`, the static preview
  flags it as `dynamic`; the live trace will still show the *real* resolved path,
  because by then the shell has expanded it.
- **Network egress is only partially contained.** firstrun blocks outbound
  `connect`, which stops essentially all TCP downloads and exfiltration. But a
  program can still send UDP datagrams (including DNS) without `connect`, so raw
  UDP egress is not blocked.
- **Not a malware sandbox.** Block mode runs the program's own (non-mutating)
  code, and exotic syscalls outside the neutralized set would pass through. It's
  for understanding ordinary commands, not for safely detonating code you
  already distrust. See [SECURITY.md](../SECURITY.md).

## Narration

`internal/narrate` turns the `Plan` into a short paragraph. With no model
configured it composes the summary deterministically from the plan. With a model
(Anthropic, OpenAI, or a local Ollama via `internal/llm`) it asks for a friendlier
explanation, sending only the *command text* — never your files — and silently
falls back to the offline summary if the model is unavailable.
