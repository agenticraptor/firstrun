package effect

import (
	"strings"
	"testing"
)

func has(effs []Effect, k Kind, targetContains string) bool {
	for _, e := range effs {
		if e.Kind == k && (targetContains == "" || strings.Contains(e.Target, targetContains)) {
			return true
		}
	}
	return false
}

func TestRmDeletes(t *testing.T) {
	effs := Derive([]string{"rm", "-rf", "build", "dist"})
	if !has(effs, DeleteFile, "build") || !has(effs, DeleteFile, "dist") {
		t.Fatalf("rm should delete build and dist, got %+v", effs)
	}
}

func TestDdParsesIfOf(t *testing.T) {
	effs := Derive([]string{"dd", "if=/dev/zero", "of=/dev/sda", "bs=1M"})
	if !has(effs, ReadFile, "/dev/zero") {
		t.Fatalf("dd should read if=, got %+v", effs)
	}
	if !has(effs, WriteFile, "/dev/sda") {
		t.Fatalf("dd should write of=, got %+v", effs)
	}
}

func TestCurlIsNetwork(t *testing.T) {
	effs := Derive([]string{"curl", "-fsSL", "https://example.test/x.sh"})
	if !has(effs, Network, "example.test") {
		t.Fatalf("curl should be a network effect, got %+v", effs)
	}
}

func TestWgetOutputDest(t *testing.T) {
	effs := Derive([]string{"wget", "-O", "/tmp/out", "https://example.test/x"})
	if !has(effs, WriteFile, "/tmp/out") {
		t.Fatalf("wget -O should write the dest, got %+v", effs)
	}
}

func TestSudoUnwrapsInner(t *testing.T) {
	effs := Derive([]string{"sudo", "rm", "-rf", "/var/log/syslog"})
	if !has(effs, Privilege, "") {
		t.Fatalf("sudo should add a privilege effect, got %+v", effs)
	}
	if !has(effs, DeleteFile, "/var/log/syslog") {
		t.Fatalf("sudo should surface the inner rm, got %+v", effs)
	}
}

func TestMoveHasSrcAndDst(t *testing.T) {
	effs := Derive([]string{"mv", "a.txt", "b.txt"})
	if !has(effs, RenamePath, "a.txt") || !has(effs, WriteFile, "b.txt") {
		t.Fatalf("mv should rename a -> b, got %+v", effs)
	}
}

func TestUnknownCommandIsExec(t *testing.T) {
	effs := Derive([]string{"frobnicate", "--turbo"})
	if !has(effs, Exec, "frobnicate") {
		t.Fatalf("unknown command should be an exec effect, got %+v", effs)
	}
	if !strings.Contains(effs[0].Detail, "unrecognized") {
		t.Fatalf("unknown command should note it is unrecognized, got %+v", effs)
	}
}

func TestFindDelete(t *testing.T) {
	effs := Derive([]string{"find", ".", "-name", "*.tmp", "-delete"})
	if !has(effs, DeleteFile, "") {
		t.Fatalf("find -delete should delete, got %+v", effs)
	}
}

func TestMutatingClassification(t *testing.T) {
	if ReadFile.Mutating() {
		t.Fatal("ReadFile should not be mutating")
	}
	if !DeleteFile.Mutating() {
		t.Fatal("DeleteFile should be mutating")
	}
}
