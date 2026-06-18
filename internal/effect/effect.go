// Package effect turns a single command's argument vector into a set of
// predicted, neutral effects — what it reads, writes, deletes, downloads, or
// executes. The output is deliberately conservative and descriptive (it never
// decides what is "dangerous"; that is the risk package's job) and it never
// runs anything.
package effect

import (
	"path/filepath"
	"strings"
)

// Kind enumerates the categories of effect a command can have. The order is
// also used as a stable sort key when effects are merged.
type Kind int

// Effect kinds, shared with the syscall tracer so static and live previews
// render identically.
const (
	Unknown Kind = iota
	ReadFile
	WriteFile
	CreateFile
	DeleteFile
	RenamePath
	CreateDir
	DeleteDir
	Chmod
	Chown
	SymLink
	Network        // outbound connection or download
	Listen         // binds a listening socket
	Exec           // executes another program
	Privilege      // privilege escalation / mount / setuid
	ProcessControl // sends signals / kills processes
	ShellPipe      // pipes fetched content into an interpreter
	EnvMutate      // edits the environment, shell profile, or PATH
	PackageInstall // installs software via a package manager
)

// Label is a short, human-readable name for the kind.
func (k Kind) Label() string {
	switch k {
	case ReadFile:
		return "read"
	case WriteFile:
		return "write"
	case CreateFile:
		return "create"
	case DeleteFile:
		return "delete"
	case RenamePath:
		return "rename"
	case CreateDir:
		return "mkdir"
	case DeleteDir:
		return "rmdir"
	case Chmod:
		return "chmod"
	case Chown:
		return "chown"
	case SymLink:
		return "symlink"
	case Network:
		return "network"
	case Listen:
		return "listen"
	case Exec:
		return "exec"
	case Privilege:
		return "privilege"
	case ProcessControl:
		return "signal"
	case ShellPipe:
		return "pipe-to-shell"
	case EnvMutate:
		return "env"
	case PackageInstall:
		return "install"
	default:
		return "unknown"
	}
}

// Mutating reports whether the effect changes state on the machine (as opposed
// to only reading). The syscall tracer neutralizes mutating operations in
// preview mode.
func (k Kind) Mutating() bool {
	switch k {
	case ReadFile, Unknown, Listen:
		return false
	default:
		return true
	}
}

// Effect is a single predicted action.
type Effect struct {
	Kind   Kind
	Target string // path, host, program, etc. (may be empty)
	Detail string // optional human note
}

// Derive returns the predicted effects of a single command given its argument
// vector (argv[0] is the program). It recognizes a broad catalog of common,
// high-stakes commands and falls back to a generic "executes a program" effect
// for anything it does not know.
func Derive(argv []string) []Effect {
	if len(argv) == 0 {
		return nil
	}
	bin := base(argv[0])
	args := argv[1:]
	ops := operands(args)

	switch bin {
	case "rm":
		return paths(DeleteFile, ops, deletionDetail(args))
	case "rmdir":
		return paths(DeleteDir, ops, "")
	case "unlink":
		return paths(DeleteFile, ops, "")
	case "shred":
		return paths(DeleteFile, ops, "overwrites then removes (irrecoverable)")
	case "mv":
		return moveEffects(ops)
	case "cp", "rsync", "scp":
		return copyEffects(bin, ops, args)
	case "dd":
		return ddEffects(args)
	case "tee":
		return paths(WriteFile, ops, "")
	case "truncate":
		return paths(WriteFile, ops, "truncates")
	case "touch":
		return paths(CreateFile, ops, "creates if absent / updates mtime")
	case "mkdir":
		return paths(CreateDir, ops, "")
	case "ln":
		return linkEffects(args, ops)
	case "chmod":
		return modeEffects(Chmod, ops, chmodDetail(args))
	case "chown", "chgrp":
		return modeEffects(Chown, ops, "")
	case "cat", "less", "more", "head", "tail", "grep", "wc", "sort":
		return paths(ReadFile, ops, "")
	case "echo", "printf", "print", "true", "false", ":", "test", "[",
		"pwd", "cd", "sleep", "which", "type", "basename", "dirname", "date",
		"whoami", "id", "uname", "env", "clear", "tput", "seq", "yes", "read",
		"hostname", "tty", "stty", "expr", "let":
		return nil // benign: no notable filesystem or network effect by itself
	case "curl", "wget", "fetch":
		return downloadEffects(bin, args)
	case "ssh", "telnet", "nc", "ncat", "netcat":
		return []Effect{{Network, hostArg(ops), "opens a network connection"}}
	case "git":
		return gitEffects(args)
	case "sudo", "doas":
		return sudoEffects(args)
	case "su":
		return []Effect{{Privilege, "", "switches user (often root)"}}
	case "mount", "umount":
		return []Effect{{Privilege, strings.Join(ops, " "), "changes mounted filesystems"}}
	case "kill", "pkill", "killall":
		return []Effect{{ProcessControl, strings.Join(ops, " "), "sends a signal to other processes"}}
	case "systemctl", "service", "launchctl":
		return []Effect{{ProcessControl, strings.Join(ops, " "), "controls system services"}}
	case "reboot", "shutdown", "halt", "poweroff":
		return []Effect{{Privilege, "", "powers down or restarts the machine"}}
	case "mkfs", "fdisk", "parted", "mke2fs", "mkswap":
		return []Effect{{WriteFile, strings.Join(ops, " "), "writes a filesystem / partition table to a disk"}}
	case "apt", "apt-get", "yum", "dnf", "pacman", "brew", "snap", "zypper":
		return []Effect{{PackageInstall, strings.Join(ops, " "), bin + " package operation"}}
	case "npm", "pnpm", "yarn", "pip", "pip3", "gem", "cargo", "go":
		return pkgToolEffects(bin, args)
	case "docker", "podman", "kubectl":
		return []Effect{{Exec, bin, "controls containers / clusters"}}
	case "sh", "bash", "zsh", "dash", "ksh", "fish":
		return shellEffects(bin, args)
	case "eval", "source", ".":
		return []Effect{{Exec, strings.Join(ops, " "), "executes code in the current shell"}}
	case "export", "set", "unset":
		return []Effect{{EnvMutate, strings.Join(ops, " "), "changes environment variables"}}
	case "crontab":
		return []Effect{{EnvMutate, "", "edits scheduled cron jobs"}}
	case "find":
		return findEffects(args, ops)
	case "xargs":
		return []Effect{{Exec, firstNonFlag(ops), "runs a command for each input line"}}
	case "make":
		return []Effect{{Exec, "make " + strings.Join(ops, " "), "runs a build target's recipe"}}
	case "python", "python3", "node", "ruby", "perl", "php":
		return interpreterEffects(bin, ops)
	default:
		return []Effect{{Exec, argv[0], "runs an unrecognized program — effects unknown"}}
	}
}

func moveEffects(ops []string) []Effect {
	if len(ops) >= 2 {
		dst := ops[len(ops)-1]
		var out []Effect
		for _, src := range ops[:len(ops)-1] {
			out = append(out, Effect{RenamePath, src, "moved to " + dst})
		}
		out = append(out, Effect{WriteFile, dst, "destination of the move"})
		return out
	}
	return paths(RenamePath, ops, "")
}

func copyEffects(bin string, ops []string, args []string) []Effect {
	var out []Effect
	if len(ops) >= 2 {
		dst := ops[len(ops)-1]
		for _, src := range ops[:len(ops)-1] {
			out = append(out, Effect{ReadFile, src, "source"})
		}
		out = append(out, Effect{WriteFile, dst, bin + " destination"})
	} else {
		out = paths(ReadFile, ops, "")
	}
	if bin == "rsync" && hasFlag(args, "--delete") {
		out = append(out, Effect{DeleteFile, "extraneous files in destination", "--delete removes files not present in source"})
	}
	return out
}

func ddEffects(args []string) []Effect {
	var out []Effect
	for _, a := range args {
		switch {
		case strings.HasPrefix(a, "if="):
			out = append(out, Effect{ReadFile, strings.TrimPrefix(a, "if="), "input"})
		case strings.HasPrefix(a, "of="):
			out = append(out, Effect{WriteFile, strings.TrimPrefix(a, "of="), "output — overwrites the target block-for-block"})
		}
	}
	if len(out) == 0 {
		out = append(out, Effect{WriteFile, "", "raw block copy"})
	}
	return out
}

func linkEffects(args, ops []string) []Effect {
	target := ""
	if len(ops) > 0 {
		target = ops[len(ops)-1]
	}
	detail := "creates a hard link"
	if hasShortFlag(args, 's') {
		detail = "creates a symbolic link"
	}
	return []Effect{{SymLink, target, detail}}
}

func downloadEffects(bin string, args []string) []Effect {
	var out []Effect
	for _, u := range urls(args) {
		out = append(out, Effect{Network, u, "fetches over the network"})
	}
	if len(out) == 0 {
		out = append(out, Effect{Network, "", "fetches over the network"})
	}
	// Output destination.
	if dst, ok := downloadDest(bin, args); ok {
		out = append(out, Effect{WriteFile, dst, "saves the downloaded content"})
	}
	return out
}

func gitEffects(args []string) []Effect {
	sub := firstNonFlag(args)
	switch sub {
	case "clone", "fetch", "pull", "push":
		return []Effect{{Network, "remote repository", "git " + sub}}
	case "clean":
		return []Effect{{DeleteFile, "untracked files", "git clean removes untracked files"}}
	case "reset":
		return []Effect{{WriteFile, "working tree / index", "git reset"}}
	case "checkout", "switch", "restore":
		return []Effect{{WriteFile, "working tree", "overwrites tracked files"}}
	default:
		return []Effect{{Exec, "git " + sub, ""}}
	}
}

func sudoEffects(args []string) []Effect {
	out := []Effect{{Privilege, "", "runs the rest of the command as root"}}
	// The wrapped command's own effects, if any.
	inner := dropSudoFlags(args)
	if len(inner) > 0 {
		out = append(out, Derive(inner)...)
	}
	return out
}

func pkgToolEffects(bin string, args []string) []Effect {
	sub := firstNonFlag(args)
	switch bin {
	case "npm", "pnpm", "yarn":
		if sub == "install" || sub == "i" || sub == "add" || sub == "ci" {
			return []Effect{{PackageInstall, "node_modules", "downloads and installs packages (may run install scripts)"}, {Network, "registry", ""}}
		}
		if sub == "run" {
			return []Effect{{Exec, "package.json script: " + firstNonFlagAfter(args, sub), ""}}
		}
	case "pip", "pip3":
		if sub == "install" {
			return []Effect{{PackageInstall, "python packages", "downloads and installs packages"}, {Network, "PyPI", ""}}
		}
	case "go":
		if sub == "install" || sub == "get" {
			return []Effect{{PackageInstall, "go modules", ""}, {Network, "module proxy", ""}}
		}
		if sub == "run" {
			return []Effect{{Exec, "go program", ""}, {Network, "module proxy", ""}}
		}
	case "cargo":
		if sub == "install" || sub == "build" || sub == "run" {
			return []Effect{{PackageInstall, "crates", ""}, {Network, "crates.io", ""}}
		}
	}
	return []Effect{{Exec, bin + " " + sub, ""}}
}

func shellEffects(bin string, args []string) []Effect {
	// `sh -c '...'` runs an inline script; `sh script.sh` runs a file.
	for i, a := range args {
		if a == "-c" && i+1 < len(args) {
			return []Effect{{Exec, "inline " + bin + " script", "interprets arbitrary shell code"}}
		}
	}
	if f := firstNonFlag(args); f != "" {
		return []Effect{{Exec, f, "runs a shell script"}}
	}
	return []Effect{{Exec, bin, "starts a shell"}}
}

func interpreterEffects(bin string, ops []string) []Effect {
	if f := firstNonFlag(ops); f != "" {
		return []Effect{{Exec, f, "runs a " + bin + " program"}}
	}
	return []Effect{{Exec, bin, "starts the " + bin + " interpreter"}}
}

func findEffects(args, ops []string) []Effect {
	var out []Effect
	root := "."
	if len(ops) > 0 {
		root = ops[0]
	}
	out = append(out, Effect{ReadFile, root, "walks the directory tree"})
	if hasFlag(args, "-delete") {
		out = append(out, Effect{DeleteFile, "matching files under " + root, "-delete removes every match"})
	}
	if hasFlag(args, "-exec") || hasFlag(args, "-execdir") {
		out = append(out, Effect{Exec, "command per match", "-exec runs a command for each match"})
	}
	return out
}

// ---- helpers ----

// modeEffects handles chmod/chown, whose first operand is the mode or owner
// spec (not a path) and must not be treated as a target.
func modeEffects(k Kind, ops []string, detail string) []Effect {
	if len(ops) > 1 {
		ops = ops[1:]
	}
	return paths(k, ops, detail)
}

func paths(k Kind, ops []string, detail string) []Effect {
	if len(ops) == 0 {
		return []Effect{{k, "", detail}}
	}
	out := make([]Effect, 0, len(ops))
	for _, p := range ops {
		out = append(out, Effect{k, p, detail})
	}
	return out
}

func base(p string) string {
	return filepath.Base(strings.TrimSpace(p))
}

// operands returns the non-flag arguments (a rough split: anything not starting
// with '-', plus a lone "-"). Good enough for previewing path targets.
func operands(args []string) []string {
	var out []string
	for _, a := range args {
		if a == "-" || !strings.HasPrefix(a, "-") {
			if !strings.Contains(a, "=") || !strings.HasPrefix(a, "-") {
				out = append(out, a)
			}
		}
	}
	return out
}

func firstNonFlag(args []string) string {
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			return a
		}
	}
	return ""
}

func firstNonFlagAfter(args []string, after string) string {
	seen := false
	for _, a := range args {
		if seen && !strings.HasPrefix(a, "-") {
			return a
		}
		if a == after {
			seen = true
		}
	}
	return ""
}

func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

// hasShortFlag reports whether a bundled short flag (e.g. -s within -sf) is set.
func hasShortFlag(args []string, f byte) bool {
	for _, a := range args {
		if strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") {
			for i := 1; i < len(a); i++ {
				if a[i] == f {
					return true
				}
			}
		}
	}
	return false
}

func deletionDetail(args []string) string {
	rec := hasShortFlag(args, 'r') || hasShortFlag(args, 'R') || hasFlag(args, "--recursive")
	force := hasShortFlag(args, 'f') || hasFlag(args, "--force")
	switch {
	case rec && force:
		return "recursive, forced — no prompt, includes subdirectories"
	case rec:
		return "recursive — includes subdirectories"
	case force:
		return "forced — no confirmation prompt"
	}
	return ""
}

func chmodDetail(args []string) string {
	for _, a := range args {
		if a == "777" || strings.HasSuffix(a, "777") {
			return "mode 777 — world-writable"
		}
	}
	if hasShortFlag(args, 'R') || hasFlag(args, "--recursive") {
		return "recursive"
	}
	return ""
}

func urls(args []string) []string {
	var out []string
	for _, a := range args {
		if strings.HasPrefix(a, "http://") || strings.HasPrefix(a, "https://") ||
			strings.HasPrefix(a, "ftp://") {
			out = append(out, a)
		}
	}
	return out
}

func hostArg(ops []string) string {
	if len(ops) > 0 {
		return ops[0]
	}
	return ""
}

func downloadDest(bin string, args []string) (string, bool) {
	for i, a := range args {
		if bin == "wget" && (a == "-O" || a == "--output-document") && i+1 < len(args) {
			return args[i+1], true
		}
		if bin == "curl" && (a == "-o" || a == "--output") && i+1 < len(args) {
			return args[i+1], true
		}
		if bin == "curl" && (a == "-O" || a == "--remote-name") {
			return "a file named after the URL", true
		}
	}
	return "", false
}

func dropSudoFlags(args []string) []string {
	i := 0
	for i < len(args) {
		a := args[i]
		switch a {
		case "-u", "-g", "-p", "-C", "-h", "-U":
			i += 2 // flag takes a value
			continue
		}
		if strings.HasPrefix(a, "-") {
			i++
			continue
		}
		break
	}
	if i < len(args) {
		return args[i:]
	}
	return nil
}
