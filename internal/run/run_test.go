package run

import "testing"

func TestNativeDryRunKnown(t *testing.T) {
	argv, ok := NativeDryRun([]string{"npm", "install"})
	if !ok {
		t.Fatal("npm should advertise a native dry-run")
	}
	if argv[len(argv)-1] != "--dry-run" {
		t.Fatalf("expected --dry-run appended, got %v", argv)
	}
}

func TestNativeDryRunUnknown(t *testing.T) {
	if _, ok := NativeDryRun([]string{"rm", "-rf", "x"}); ok {
		t.Fatal("rm should not advertise a native dry-run")
	}
}

func TestNativeDryRunAlreadyPresent(t *testing.T) {
	in := []string{"rsync", "--dry-run", "a", "b"}
	out, ok := NativeDryRun(in)
	if !ok || len(out) != len(in) {
		t.Fatalf("dry-run already present should not be duplicated: %v", out)
	}
}
