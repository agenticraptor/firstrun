package trace

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/agenticraptor/firstrun/internal/effect"
)

// decision is what classify concluded about a syscall-entry.
type decision struct {
	ev       Event
	record   bool   // worth showing the user
	mutating bool   // changes state → Block mode neutralizes it
	ret      uint64 // value handed back to the program when neutralized
}

// destroyer marks a state-changing syscall we neutralize by faking success, so
// the program believes it worked and keeps going (a complete preview).
func destroyer(ev Event) decision { return decision{ev: ev, record: true, mutating: true, ret: 0} }

// readonly marks a recordable, non-mutating syscall (e.g. exec) we let run.
func readonly(ev Event) decision { return decision{ev: ev, record: true, mutating: false} }

// classify decodes a syscall-entry into a decision. Read-only and bookkeeping
// syscalls return record=false and are passed through untouched.
func classify(st *procState, pid int, regs *unix.PtraceRegs) decision {
	a := [6]uint64{regs.Rdi, regs.Rsi, regs.Rdx, regs.R10, regs.R8, regs.R9}
	str := func(addr uint64) string { return readString(st, pid, addr) }
	const cwd = int64(unix.AT_FDCWD)

	switch regs.Orig_rax {
	case unix.SYS_OPEN:
		return openDecision(resolvePath(pid, cwd, str(a[0])), a[1], "open")
	case unix.SYS_OPENAT:
		return openDecision(resolvePath(pid, int64(a[0]), str(a[1])), a[2], "openat")
	case unix.SYS_OPENAT2:
		return openDecision(resolvePath(pid, int64(a[0]), str(a[1])), readU64(st, pid, a[2]), "openat2")
	case unix.SYS_CREAT:
		return openFail(effect.CreateFile, resolvePath(pid, cwd, str(a[0])), "creat")
	case unix.SYS_UNLINK:
		return destroyer(Event{Op: effect.DeleteFile, Target: resolvePath(pid, cwd, str(a[0])), Syscall: "unlink"})
	case unix.SYS_UNLINKAT:
		op := effect.DeleteFile
		if a[2]&uint64(unix.AT_REMOVEDIR) != 0 {
			op = effect.DeleteDir
		}
		return destroyer(Event{Op: op, Target: resolvePath(pid, int64(a[0]), str(a[1])), Syscall: "unlinkat"})
	case unix.SYS_RENAME:
		return destroyer(Event{Op: effect.RenamePath, Target: resolvePath(pid, cwd, str(a[0])), Syscall: "rename"})
	case unix.SYS_RENAMEAT:
		return destroyer(Event{Op: effect.RenamePath, Target: resolvePath(pid, int64(a[0]), str(a[1])), Syscall: "renameat"})
	case unix.SYS_RENAMEAT2:
		return destroyer(Event{Op: effect.RenamePath, Target: resolvePath(pid, int64(a[0]), str(a[1])), Syscall: "renameat2"})
	case unix.SYS_MKDIR:
		return destroyer(Event{Op: effect.CreateDir, Target: resolvePath(pid, cwd, str(a[0])), Syscall: "mkdir"})
	case unix.SYS_MKDIRAT:
		return destroyer(Event{Op: effect.CreateDir, Target: resolvePath(pid, int64(a[0]), str(a[1])), Syscall: "mkdirat"})
	case unix.SYS_RMDIR:
		return destroyer(Event{Op: effect.DeleteDir, Target: resolvePath(pid, cwd, str(a[0])), Syscall: "rmdir"})
	case unix.SYS_TRUNCATE:
		return destroyer(Event{Op: effect.WriteFile, Target: resolvePath(pid, cwd, str(a[0])), Syscall: "truncate"})
	case unix.SYS_CHMOD:
		return destroyer(Event{Op: effect.Chmod, Target: resolvePath(pid, cwd, str(a[0])), Syscall: "chmod"})
	case unix.SYS_FCHMODAT:
		return destroyer(Event{Op: effect.Chmod, Target: resolvePath(pid, int64(a[0]), str(a[1])), Syscall: "fchmodat"})
	case unix.SYS_CHOWN, unix.SYS_LCHOWN:
		return destroyer(Event{Op: effect.Chown, Target: resolvePath(pid, cwd, str(a[0])), Syscall: "chown"})
	case unix.SYS_FCHOWNAT:
		return destroyer(Event{Op: effect.Chown, Target: resolvePath(pid, int64(a[0]), str(a[1])), Syscall: "fchownat"})
	case unix.SYS_FCHMOD:
		return destroyer(Event{Op: effect.Chmod, Target: resolveFd(pid, a[0]), Syscall: "fchmod"})
	case unix.SYS_FCHOWN:
		return destroyer(Event{Op: effect.Chown, Target: resolveFd(pid, a[0]), Syscall: "fchown"})
	case unix.SYS_FTRUNCATE:
		return destroyer(Event{Op: effect.WriteFile, Target: resolveFd(pid, a[0]), Syscall: "ftruncate"})
	case unix.SYS_LINK:
		return destroyer(Event{Op: effect.SymLink, Target: resolvePath(pid, cwd, str(a[1])), Syscall: "link"})
	case unix.SYS_LINKAT:
		return destroyer(Event{Op: effect.SymLink, Target: resolvePath(pid, int64(a[2]), str(a[3])), Syscall: "linkat"})
	case unix.SYS_SYMLINK:
		return destroyer(Event{Op: effect.SymLink, Target: resolvePath(pid, cwd, str(a[1])), Syscall: "symlink"})
	case unix.SYS_SYMLINKAT:
		return destroyer(Event{Op: effect.SymLink, Target: resolvePath(pid, int64(a[1]), str(a[2])), Syscall: "symlinkat"})
	case unix.SYS_MKNOD:
		return destroyer(Event{Op: effect.CreateFile, Target: resolvePath(pid, cwd, str(a[0])), Syscall: "mknod"})
	case unix.SYS_MKNODAT:
		return destroyer(Event{Op: effect.CreateFile, Target: resolvePath(pid, int64(a[0]), str(a[1])), Syscall: "mknodat"})
	case unix.SYS_UTIMENSAT, unix.SYS_UTIMES, unix.SYS_UTIME, unix.SYS_FUTIMESAT:
		return silent() // timestamp changes: neutralized, but too noisy to list
	case unix.SYS_SETXATTR, unix.SYS_LSETXATTR, unix.SYS_FSETXATTR,
		unix.SYS_REMOVEXATTR, unix.SYS_LREMOVEXATTR, unix.SYS_FREMOVEXATTR:
		return silent() // extended-attribute changes: neutralized silently
	case unix.SYS_CONNECT:
		d := destroyer(Event{Op: effect.Network, Target: readSockaddr(st, pid, a[1], a[2]), Syscall: "connect"})
		d.ret = negECONNREFUSED // let the program see a normal "connection refused"
		return d
	case unix.SYS_EXECVE:
		return readonly(Event{Op: effect.Exec, Target: str(a[0]), Syscall: "execve"})
	case unix.SYS_EXECVEAT:
		return readonly(Event{Op: effect.Exec, Target: str(a[1]), Syscall: "execveat"})
	case unix.SYS_KILL, unix.SYS_TKILL, unix.SYS_TGKILL:
		return destroyer(Event{Op: effect.ProcessControl, Target: fmt.Sprintf("pid %d", int(int64(a[0]))), Syscall: "kill"})
	case unix.SYS_PTRACE:
		return destroyer(Event{Op: effect.ProcessControl, Target: "another process", Syscall: "ptrace"})
	case unix.SYS_MOUNT:
		return destroyer(Event{Op: effect.Privilege, Target: str(a[1]), Syscall: "mount"})
	case unix.SYS_UMOUNT2:
		return destroyer(Event{Op: effect.Privilege, Target: str(a[0]), Syscall: "umount2"})
	case unix.SYS_SETUID, unix.SYS_SETGID, unix.SYS_SETREUID, unix.SYS_SETREGID, unix.SYS_SETRESUID, unix.SYS_SETRESGID:
		return destroyer(Event{Op: effect.Privilege, Target: "change uid/gid", Syscall: "setuid"})
	case unix.SYS_REBOOT:
		return destroyer(Event{Op: effect.Privilege, Target: "reboot", Syscall: "reboot"})
	case unix.SYS_INIT_MODULE, unix.SYS_FINIT_MODULE, unix.SYS_DELETE_MODULE:
		return destroyer(Event{Op: effect.Privilege, Target: "kernel module", Syscall: "module"})
	// Bypass / escalation primitives. io_uring can perform file and network I/O
	// without the per-operation syscalls we watch, so we make the program think
	// it is unavailable (-ENOSYS), sending it back to ordinary, traced syscalls.
	// bpf and cross-process memory writes are simply refused.
	case unix.SYS_IO_URING_SETUP, unix.SYS_IO_URING_ENTER, unix.SYS_IO_URING_REGISTER:
		return decision{ev: Event{Op: effect.Privilege, Target: "io_uring (neutralized so I/O stays visible)", Syscall: "io_uring"}, record: true, mutating: true, ret: sentinelENOSYS}
	case unix.SYS_BPF:
		return decision{ev: Event{Op: effect.Privilege, Target: "bpf", Syscall: "bpf"}, record: true, mutating: true, ret: negEPERM}
	case unix.SYS_PROCESS_VM_WRITEV:
		return decision{ev: Event{Op: effect.ProcessControl, Target: "another process's memory", Syscall: "process_vm_writev"}, record: true, mutating: true, ret: negEPERM}
	}
	return decision{}
}

// silent marks a mutating syscall we neutralize but don't surface in the
// preview (timestamp/xattr tweaks): blocked for safety, hidden to reduce noise.
func silent() decision { return decision{mutating: true, record: false, ret: 0} }

// resolveFd turns a file descriptor into the path behind it, for fd-based
// syscalls like fchmod/fchown/ftruncate.
func resolveFd(pid int, fd uint64) string {
	if p, err := os.Readlink(fmt.Sprintf("/proc/%d/fd/%d", pid, int(fd))); err == nil && p != "" {
		return p
	}
	return "an open file"
}

// openDecision records and (for writes) neutralizes an open/openat. Read-only
// opens are passed through unrecorded; write opens fail with EPERM since we
// cannot safely fake a usable file descriptor.
func openDecision(path string, flags uint64, name string) decision {
	if !isWrite(flags) {
		return decision{} // read-only open: let it through, don't record
	}
	op := effect.WriteFile
	if flags&uint64(unix.O_CREAT) != 0 {
		op = effect.CreateFile
	}
	return openFail(op, path, name)
}

func openFail(op effect.Kind, path, name string) decision {
	return decision{ev: Event{Op: op, Target: path, Syscall: name}, record: true, mutating: true, ret: negEPERM}
}

func isWrite(flags uint64) bool {
	switch flags & 0x3 { // O_ACCMODE
	case uint64(unix.O_WRONLY), uint64(unix.O_RDWR):
		return true
	}
	return flags&uint64(unix.O_CREAT|unix.O_TRUNC|unix.O_APPEND) != 0
}

// resolvePath turns a possibly-relative path into an absolute one using the
// tracee's cwd (for AT_FDCWD) or the directory behind a real dirfd.
func resolvePath(pid int, dirfd int64, p string) string {
	if p == "" || strings.HasPrefix(p, "/") {
		return p
	}
	var base string
	if dirfd == int64(unix.AT_FDCWD) {
		base, _ = os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
	} else if dirfd >= 0 {
		base, _ = os.Readlink(fmt.Sprintf("/proc/%d/fd/%d", pid, dirfd))
	}
	if base == "" {
		return p
	}
	return filepath.Join(base, p)
}

func readMem(st *procState, pid int, addr uint64, n int) []byte {
	if addr == 0 || n <= 0 {
		return nil
	}
	f := st.memFile(pid)
	if f == nil {
		return nil
	}
	buf := make([]byte, n)
	m, _ := f.ReadAt(buf, int64(addr))
	if m <= 0 {
		return nil
	}
	return buf[:m]
}

func readString(st *procState, pid int, addr uint64) string {
	b := readMem(st, pid, addr, 4096)
	if len(b) == 0 {
		b = readMem(st, pid, addr, 256) // retry in case 4096 crossed a page edge
	}
	if i := bytes.IndexByte(b, 0); i >= 0 {
		return string(b[:i])
	}
	return string(b)
}

func readU64(st *procState, pid int, addr uint64) uint64 {
	b := readMem(st, pid, addr, 8)
	if len(b) < 8 {
		return 0
	}
	return binary.LittleEndian.Uint64(b)
}

// readSockaddr decodes a connect() target into a host:port (or unix:path).
func readSockaddr(st *procState, pid int, addr, length uint64) string {
	n := int(length)
	if n <= 0 || n > 128 {
		n = 128
	}
	b := readMem(st, pid, addr, n)
	if len(b) < 2 {
		return ""
	}
	switch binary.LittleEndian.Uint16(b[0:2]) {
	case unix.AF_INET:
		if len(b) >= 8 {
			port := int(b[2])<<8 | int(b[3])
			return fmt.Sprintf("%s:%d", net.IP(b[4:8]).String(), port)
		}
	case unix.AF_INET6:
		if len(b) >= 24 {
			port := int(b[2])<<8 | int(b[3])
			return fmt.Sprintf("[%s]:%d", net.IP(b[8:24]).String(), port)
		}
	case unix.AF_UNIX:
		s := b[2:]
		if i := bytes.IndexByte(s, 0); i >= 0 {
			s = s[:i]
		}
		return "unix:" + string(s)
	}
	return "a network socket"
}
