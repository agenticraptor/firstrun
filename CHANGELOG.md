# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Security

- Block mode now neutralizes fd-based mutations (`fchmod`, `fchown`,
  `ftruncate`) — a program can no longer change a file it opened read-only —
  plus timestamp and extended-attribute changes.
- Neutralized the `io_uring`, `bpf`, and `process_vm_writev` bypass primitives so
  a program cannot perform hidden I/O outside the syscalls firstrun watches.
- Redact credential-looking substrings (Authorization/Bearer headers, API keys,
  tokens) from command text before it is sent to a cloud narration model.

### Fixed

- Fixed a data race on the trace result between the watchdog and the trace loop.
- `firstrun` with no command on an interactive terminal now shows help instead of
  blocking on stdin.

## [0.1.0] - 2026-06-16

### Added

- Initial release. 🎉
- Static preview of any command or script: parses shell syntax (pipelines,
  redirections, logical operators), recognizes a broad catalog of common
  commands, and predicts what each will read, write, delete, download, or run.
- Risk flags for the things worth a second look: destructive deletes, raw-disk
  writes, piping a download straight into a shell (`curl … | bash`), privilege
  escalation, world-writable permissions, plain-HTTP fetches, and writes into
  system directories.
- **Live syscall-tracing preview (linux/amd64):** runs the command under ptrace
  while neutralizing every state-changing syscall, so you see exactly what it
  *would* do — every file it would write, delete, rename, chmod, or connect to —
  without it touching your machine. Falls back to static analysis elsewhere.
- Plain-English narration of the plan, offline by default, with optional
  Anthropic / OpenAI / local-Ollama models (bring your own key).
- Interactive confirm flow: explain → preview → run, with the menu readable even
  when a script is piped in (`curl … | firstrun`).
- `firstrun explain` (analyze only, never runs), with `term`, `plain`,
  `markdown`, and `json` output; plus `config`, `doctor`, and `version`.
- Single static binary with no runtime dependencies; builds for macOS, Linux,
  and Windows (amd64 + arm64).

[Unreleased]: https://github.com/agenticraptor/firstrun/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/agenticraptor/firstrun/releases/tag/v0.1.0
