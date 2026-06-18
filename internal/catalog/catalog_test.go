package catalog

import "testing"

func TestLookupKnown(t *testing.T) {
	if _, ok := Lookup("rm"); !ok {
		t.Fatal("rm should be known")
	}
	if _, ok := Lookup("/usr/bin/rm"); !ok {
		t.Fatal("a full path should resolve by base name")
	}
}

func TestLookupUnknown(t *testing.T) {
	if _, ok := Lookup("frobnicate"); ok {
		t.Fatal("frobnicate should not be known")
	}
	if got := Summary("frobnicate"); got == "" {
		t.Fatal("Summary should always return a fallback")
	}
}

func TestDryRunFlag(t *testing.T) {
	if flag, ok := DryRunFlag("rsync"); !ok || flag != "--dry-run" {
		t.Fatalf("rsync dry-run flag = %q, %v", flag, ok)
	}
	if _, ok := DryRunFlag("rm"); ok {
		t.Fatal("rm has no native dry-run flag")
	}
}
