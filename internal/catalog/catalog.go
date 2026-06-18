// Package catalog holds firstrun's human-facing knowledge about common
// commands: a one-line description of what each does, and whether the command
// has a native "dry run" mode firstrun can offer instead of executing for real.
// It is pure data with no side effects.
package catalog

import (
	"path/filepath"
	"strings"
)

// Entry describes one known command.
type Entry struct {
	Summary  string // one-line, plain-English description
	DryRun   string // native dry-run flag, if any (e.g. "--dry-run"); "" if none
	Category string // loose grouping, e.g. "filesystem", "network", "package"
}

var entries = map[string]Entry{
	"rm":        {"Delete files and directories", "", "filesystem"},
	"rmdir":     {"Remove empty directories", "", "filesystem"},
	"unlink":    {"Delete a single file", "", "filesystem"},
	"shred":     {"Overwrite then delete a file so it can't be recovered", "", "filesystem"},
	"mv":        {"Move or rename files", "", "filesystem"},
	"cp":        {"Copy files and directories", "", "filesystem"},
	"dd":        {"Copy raw bytes between files or devices", "", "filesystem"},
	"tee":       {"Write input to a file (and pass it through)", "", "filesystem"},
	"truncate":  {"Shrink or extend a file to a given size", "", "filesystem"},
	"touch":     {"Create empty files or update timestamps", "", "filesystem"},
	"mkdir":     {"Create directories", "", "filesystem"},
	"ln":        {"Create hard or symbolic links", "", "filesystem"},
	"chmod":     {"Change file permission bits", "", "filesystem"},
	"chown":     {"Change file ownership", "", "filesystem"},
	"chgrp":     {"Change file group ownership", "", "filesystem"},
	"find":      {"Search a directory tree (and optionally act on matches)", "", "filesystem"},
	"rsync":     {"Synchronize files between locations", "--dry-run", "filesystem"},
	"curl":      {"Transfer data from or to a URL", "", "network"},
	"wget":      {"Download files over the network", "", "network"},
	"fetch":     {"Download files over the network", "", "network"},
	"ssh":       {"Open a secure shell to a remote host", "", "network"},
	"scp":       {"Copy files to or from a remote host", "", "network"},
	"nc":        {"Open a raw network connection", "", "network"},
	"git":       {"Run a Git version-control operation", "", "vcs"},
	"sudo":      {"Run a command with elevated (root) privileges", "", "privilege"},
	"doas":      {"Run a command as another user", "", "privilege"},
	"su":        {"Switch to another user account", "", "privilege"},
	"mount":     {"Attach a filesystem", "", "system"},
	"umount":    {"Detach a filesystem", "", "system"},
	"kill":      {"Send a signal to a process", "", "process"},
	"pkill":     {"Signal processes by name", "", "process"},
	"killall":   {"Signal all processes with a given name", "", "process"},
	"systemctl": {"Control system services", "", "process"},
	"service":   {"Control a system service", "", "process"},
	"reboot":    {"Restart the machine", "", "system"},
	"shutdown":  {"Power down or restart the machine", "", "system"},
	"halt":      {"Stop the machine", "", "system"},
	"mkfs":      {"Create a filesystem on a device (erases it)", "", "system"},
	"fdisk":     {"Edit a disk's partition table", "", "system"},
	"apt":       {"Install or manage Debian/Ubuntu packages", "--dry-run", "package"},
	"apt-get":   {"Install or manage Debian/Ubuntu packages", "--dry-run", "package"},
	"yum":       {"Install or manage RPM packages", "", "package"},
	"dnf":       {"Install or manage RPM packages", "", "package"},
	"pacman":    {"Install or manage Arch packages", "", "package"},
	"brew":      {"Install or manage Homebrew packages", "", "package"},
	"snap":      {"Install or manage snap packages", "", "package"},
	"npm":       {"Run a Node package-manager operation", "--dry-run", "package"},
	"pnpm":      {"Run a Node package-manager operation", "", "package"},
	"yarn":      {"Run a Node package-manager operation", "", "package"},
	"pip":       {"Install or manage Python packages", "--dry-run", "package"},
	"pip3":      {"Install or manage Python packages", "--dry-run", "package"},
	"gem":       {"Install or manage Ruby gems", "", "package"},
	"cargo":     {"Build or install Rust crates", "", "package"},
	"go":        {"Run a Go toolchain command", "-n", "package"},
	"make":      {"Run targets from a Makefile", "--dry-run", "build"},
	"docker":    {"Manage containers and images", "", "container"},
	"podman":    {"Manage containers and images", "", "container"},
	"kubectl":   {"Control a Kubernetes cluster", "--dry-run=client", "container"},
	"sh":        {"Interpret a shell script", "", "shell"},
	"bash":      {"Interpret a shell script", "", "shell"},
	"zsh":       {"Interpret a shell script", "", "shell"},
	"eval":      {"Execute a string as shell code", "", "shell"},
	"source":    {"Execute a script in the current shell", "", "shell"},
	"crontab":   {"Edit scheduled cron jobs", "", "system"},
	"export":    {"Set an environment variable", "", "shell"},
	"cat":       {"Print the contents of files", "", "read"},
	"echo":      {"Print text to the terminal", "", "shell"},
	"printf":    {"Print formatted text", "", "shell"},
	"ls":        {"List directory contents", "", "read"},
	"pwd":       {"Print the current directory", "", "read"},
	"grep":      {"Search text for a pattern", "", "read"},
	"head":      {"Print the start of a file", "", "read"},
	"tail":      {"Print the end of a file", "", "read"},
	"sleep":     {"Wait for a while", "", "shell"},
	"env":       {"Run a command with a modified environment", "", "shell"},
	"date":      {"Print or set the system date", "", "read"},
	"whoami":    {"Print the current user", "", "read"},
	"true":      {"Do nothing, successfully", "", "shell"},
	"false":     {"Do nothing, unsuccessfully", "", "shell"},
	"tar":       {"Create or extract a tar archive", "", "archive"},
	"unzip":     {"Extract a zip archive", "", "archive"},
	"python":    {"Run a Python program", "", "shell"},
	"python3":   {"Run a Python program", "", "shell"},
	"node":      {"Run a Node.js program", "", "shell"},
	"ruby":      {"Run a Ruby program", "", "shell"},
	"perl":      {"Run a Perl program", "", "shell"},
}

// Lookup returns the catalog entry for a binary path (the base name is used)
// and whether it is known.
func Lookup(binPath string) (Entry, bool) {
	e, ok := entries[base(binPath)]
	return e, ok
}

// Summary returns a one-line description of the command, or a generic fallback
// for unrecognized commands.
func Summary(binPath string) string {
	if e, ok := Lookup(binPath); ok {
		return e.Summary
	}
	return "Run " + base(binPath) + " (not in firstrun's catalog)"
}

// DryRunFlag returns the command's native dry-run flag and whether it has one.
func DryRunFlag(binPath string) (string, bool) {
	if e, ok := Lookup(binPath); ok && e.DryRun != "" {
		return e.DryRun, true
	}
	return "", false
}

// Known reports whether the command is in the catalog.
func Known(binPath string) bool {
	_, ok := Lookup(binPath)
	return ok
}

func base(p string) string {
	return filepath.Base(strings.TrimSpace(p))
}
