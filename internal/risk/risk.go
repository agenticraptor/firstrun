// Package risk applies fast, deterministic heuristics to a command and the
// effects it is predicted to have, and flags the things a person should look at
// twice before running: destructive deletions, raw-disk writes, piping a
// download straight into a shell, privilege escalation, world-writable
// permissions, and writes into system directories. None of these checks run a
// command or touch the network.
package risk

import (
	"path"
	"strings"

	"github.com/agenticraptor/firstrun/internal/effect"
	"github.com/agenticraptor/firstrun/internal/shell"
)

// Severity ranks how much attention a flag deserves.
type Severity int

// Severity levels.
const (
	Info Severity = iota
	Warn
	High
)

func (s Severity) String() string {
	switch s {
	case High:
		return "high"
	case Warn:
		return "warn"
	default:
		return "info"
	}
}

// Flag is a single risk observation.
type Flag struct {
	Severity Severity
	Label    string // short tag, e.g. "destructive-delete"
	Reason   string // one-line human explanation
}

// systemDirs are roots where writes/deletes deserve extra scrutiny.
var systemDirs = []string{"/etc", "/usr", "/bin", "/sbin", "/lib", "/boot", "/var", "/sys", "/proc", "/dev", "/System", "/Library"}

// Command returns the risk flags for a single command and its derived effects.
func Command(cmd shell.Command, effs []effect.Effect) []Flag {
	var flags []Flag
	bin := base(cmd.Bin())

	for _, e := range effs {
		switch e.Kind {
		case effect.DeleteFile, effect.DeleteDir:
			if t := e.Target; isDangerousPath(t) {
				flags = append(flags, Flag{High, "destructive-delete",
					"Deletes " + describePath(t) + " — this can be irreversible."})
			} else if strings.Contains(e.Detail, "recursive") || bin == "shred" {
				flags = append(flags, Flag{Warn, "delete",
					"Recursively or forcibly deletes files — make sure the target is right."})
			}
		case effect.WriteFile:
			if isBlockDevice(e.Target) || bin == "dd" || bin == "mkfs" {
				flags = append(flags, Flag{High, "disk-overwrite",
					"Writes raw data to " + describePath(e.Target) + " — can destroy a disk or filesystem."})
			} else if inSystemDir(e.Target) {
				flags = append(flags, Flag{Warn, "system-write",
					"Writes into a system directory (" + e.Target + ")."})
			}
		case effect.Chmod:
			if strings.Contains(e.Detail, "777") {
				flags = append(flags, Flag{Warn, "world-writable",
					"Grants world-writable permissions (777)."})
			}
		case effect.Network:
			if u := e.Target; strings.HasPrefix(u, "http://") {
				flags = append(flags, Flag{Warn, "insecure-fetch",
					"Fetches over plain HTTP (" + host(u) + ") — content can be tampered with in transit."})
			}
		case effect.Privilege:
			flags = append(flags, Flag{Warn, "privilege",
				"Runs with elevated privileges — its actions are not constrained to your user."})
		case effect.ProcessControl:
			flags = append(flags, Flag{Warn, "signals",
				"Sends signals to other processes."})
		case effect.PackageInstall:
			flags = append(flags, Flag{Info, "install",
				"Installs software, which may run package install scripts."})
		case effect.Exec:
			if strings.Contains(e.Detail, "unrecognized") {
				flags = append(flags, Flag{Info, "unknown-command",
					"firstrun doesn't recognize this program, so it can't predict what it does."})
			}
		}
	}

	if bin == "reboot" || bin == "shutdown" || bin == "halt" || bin == "poweroff" {
		flags = append(flags, Flag{High, "power", "Restarts or powers off the machine."})
	}
	if cmd.Dynamic {
		flags = append(flags, Flag{Info, "dynamic",
			"Some arguments depend on variables or command substitution, so the real targets may differ at run time."})
	}
	for _, r := range cmd.Redirects {
		if r.Writes() && inSystemDir(r.Target) {
			flags = append(flags, Flag{Warn, "system-write", "Redirects output into a system path (" + r.Target + ")."})
		}
	}
	return dedupe(flags)
}

// Pipeline returns flags that only make sense across a whole pipeline — chiefly
// "download piped straight into an interpreter" (the classic `curl … | bash`).
func Pipeline(p shell.Pipeline) []Flag {
	if len(p.Commands) < 2 {
		return nil
	}
	downloaderSeen := false
	for _, c := range p.Commands {
		b := base(c.Bin())
		if b == "curl" || b == "wget" || b == "fetch" {
			downloaderSeen = true
			continue
		}
		if downloaderSeen && isInterpreter(b) {
			return []Flag{{High, "remote-code-execution",
				"Pipes downloaded content straight into " + b + " — you'd run code you never get to read."}}
		}
	}
	return nil
}

// Max returns the highest severity among the flags (Info if there are none).
func Max(flags []Flag) Severity {
	m := Info
	for _, f := range flags {
		if f.Severity > m {
			m = f.Severity
		}
	}
	return m
}

func isInterpreter(b string) bool {
	switch b {
	case "sh", "bash", "zsh", "dash", "ksh", "fish", "python", "python3",
		"perl", "ruby", "node", "php", "eval":
		return true
	}
	return false
}

// isDangerousPath flags deletes of roots, home, wildcards, and system dirs.
func isDangerousPath(p string) bool {
	t := strings.TrimSpace(p)
	if t == "" {
		return false
	}
	switch t {
	case "/", "/*", "~", "~/", "$HOME", ".", "./", "*", "./*":
		return true
	}
	if strings.HasPrefix(t, "~") && (t == "~" || strings.HasPrefix(t, "~/")) {
		return true
	}
	return inSystemDir(t)
}

func inSystemDir(p string) bool {
	t := strings.TrimSpace(p)
	if !strings.HasPrefix(t, "/") {
		return false
	}
	clean := path.Clean(t)
	for _, d := range systemDirs {
		if clean == d || strings.HasPrefix(clean, d+"/") {
			return true
		}
	}
	return false
}

func isBlockDevice(p string) bool {
	t := strings.TrimSpace(p)
	return strings.HasPrefix(t, "/dev/sd") || strings.HasPrefix(t, "/dev/nvme") ||
		strings.HasPrefix(t, "/dev/disk") || strings.HasPrefix(t, "/dev/hd") ||
		strings.HasPrefix(t, "/dev/mmcblk") || strings.HasPrefix(t, "/dev/vd")
}

func describePath(p string) string {
	if strings.TrimSpace(p) == "" {
		return "files"
	}
	return p
}

func host(u string) string {
	u = strings.TrimPrefix(u, "http://")
	u = strings.TrimPrefix(u, "https://")
	if i := strings.IndexAny(u, "/:"); i >= 0 {
		return u[:i]
	}
	return u
}

func base(p string) string {
	return path.Base(strings.TrimSpace(p))
}

func dedupe(flags []Flag) []Flag {
	seen := map[string]bool{}
	out := flags[:0]
	for _, f := range flags {
		key := f.Label + "|" + f.Reason
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, f)
	}
	return out
}
