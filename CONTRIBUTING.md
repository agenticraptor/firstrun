# Contributing to firstrun

Thanks for your interest in contributing! firstrun aims to be a small, fast,
focused tool that helps people understand a command before they run it.
Contributions that keep it that way are especially appreciated.

## Getting started

```bash
git clone https://github.com/agenticraptor/firstrun
cd firstrun
go mod tidy        # fetch dependencies & populate go.sum
make build         # build into ./bin/firstrun
make test          # run the unit tests
make demo          # explain a sample command (never runs it)
```

Requirements:

- Go 1.22 or newer
- (optional) [`golangci-lint`](https://golangci-lint.run/) for `make lint`
- (optional) [`goreleaser`](https://goreleaser.com/) for `make snapshot`
- The live syscall tracer's tests run on **linux/amd64**; on other platforms
  those tests are skipped and firstrun uses its static preview.

## Development workflow

1. Fork the repo and create a feature branch from `main`.
2. Make your change, with tests where it makes sense.
3. Run the full check suite locally:
   ```bash
   make fmt vet test
   ```
4. Open a pull request. Fill in the PR template and link any related issue.

CI runs `gofmt`, `go vet`, `golangci-lint`, and the test suite on Linux, macOS,
and Windows. All checks must pass before review.

## Architecture at a glance

firstrun keeps each concern in a small, testable package:

- `internal/shell` — parses a command or script (via `mvdan.cc/sh`) into
  pipelines and commands, preserving redirections and flagging dynamic words.
- `internal/effect` — maps a command's argv to predicted, neutral effects
  (read/write/delete/network/exec/…). Pure and heavily unit-tested.
- `internal/catalog` — human descriptions of common commands and their native
  dry-run flags.
- `internal/risk` — deterministic danger flags (destructive deletes, raw-disk
  writes, `curl | bash`, privilege escalation, …).
- `internal/plan` — assembles the above into the `Plan` that everything renders.
- `internal/trace` — the live syscall tracer. The cross-platform types live in
  `trace.go`; the ptrace engine is in the `*_linux_amd64.go` files; other
  platforms get a stub.
- `internal/narrate`, `internal/llm` — plain-English narration (offline by
  default; optional Anthropic/OpenAI/Ollama).
- `internal/render`, `internal/tui` — output (term/plain/markdown/json) and the
  interactive confirm menu.
- `internal/run` — executes for real, runs the Block-mode preview, and surfaces
  native dry-run flags.
- `internal/cli` — the cobra command wiring.

Prefer putting logic in a pure function in `effect`, `risk`, or `catalog` (easy
to test) and keep the system calls thin.

## A note on the tracer

The Block-mode tracer must **never** let a state-changing syscall through. If you
touch `internal/trace`, please add or extend a test that runs a destructive
command and asserts the filesystem is untouched (see
`trace_linux_amd64_test.go`). Neutralization works by redirecting a mutating
syscall to a harmless `getuid` and shaping its return value — deliberately
avoiding an invalid syscall number, which a seccomp filter would turn into a
fatal `SIGSYS`.

## Commit messages

We use [Conventional Commits](https://www.conventionalcommits.org/). This keeps
the generated changelog readable and drives semantic-version bumps.

```
feat: recognize `rsync --delete` as a deletion effect
fix: parse chmod's mode argument as a mode, not a path
docs: clarify the linux-only tracer support
test: cover the curl | bash pipeline detection
chore: bump mvdan.cc/sh
```

## Coding guidelines

- **Keep dependencies minimal.** firstrun ships with a small set of direct
  dependencies. Prefer the standard library; justify any new dependency in the PR.
- **Be conservative in analysis.** When unsure, flag rather than reassure. A
  false "this is risky" is annoying; a false "this is safe" is dangerous.
- **Format with `gofmt -s`** and keep `go vet` clean.

## Good first issues

- Add more commands (and native dry-run flags) to `internal/catalog`.
- Add effect rules for more tools (`tar`, `unzip`, `kubectl apply`, …).
- Improve sockaddr decoding (record the hostname behind a `connect`).
- Port the tracer's register decoding to **linux/arm64**.
- Explore a macOS preview backend (e.g. via the Endpoint Security framework).

## Reporting bugs & requesting features

Use the [issue templates](https://github.com/agenticraptor/firstrun/issues/new/choose).
For anything security-related, please follow [SECURITY.md](SECURITY.md) instead
of opening a public issue.

## License

By contributing, you agree that your contributions will be licensed under the
[MIT License](LICENSE).
