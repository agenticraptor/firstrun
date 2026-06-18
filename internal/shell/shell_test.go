package shell

import "testing"

func TestParseSimple(t *testing.T) {
	sc, err := Parse("rm -rf build")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	cmds := sc.Commands()
	if len(cmds) != 1 {
		t.Fatalf("want 1 command, got %d", len(cmds))
	}
	got := cmds[0].Args
	want := []string{"rm", "-rf", "build"}
	if len(got) != len(want) {
		t.Fatalf("args = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("arg %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestParsePipelineKeepsCommandsTogether(t *testing.T) {
	sc, err := Parse("curl -fsSL https://x.test/install.sh | bash")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(sc.Pipelines) != 1 {
		t.Fatalf("want 1 pipeline, got %d", len(sc.Pipelines))
	}
	if len(sc.Pipelines[0].Commands) != 2 {
		t.Fatalf("want 2 commands in the pipe, got %d", len(sc.Pipelines[0].Commands))
	}
	if sc.Pipelines[0].Commands[0].Bin() != "curl" || sc.Pipelines[0].Commands[1].Bin() != "bash" {
		t.Fatalf("unexpected pipe commands: %+v", sc.Pipelines[0].Commands)
	}
}

func TestParseLogicalOperatorsSplit(t *testing.T) {
	sc, err := Parse("mkdir x && cd x")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(sc.Pipelines) != 2 {
		t.Fatalf("&& should make 2 pipelines, got %d", len(sc.Pipelines))
	}
}

func TestRedirectionCaptured(t *testing.T) {
	sc, err := Parse("echo hi > /etc/motd")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	cmd := sc.Commands()[0]
	if len(cmd.Redirects) != 1 {
		t.Fatalf("want 1 redirect, got %d", len(cmd.Redirects))
	}
	if !cmd.Redirects[0].Writes() || cmd.Redirects[0].Target != "/etc/motd" {
		t.Fatalf("unexpected redirect: %+v", cmd.Redirects[0])
	}
}

func TestDynamicWordFlagged(t *testing.T) {
	sc, err := Parse("rm -rf $TARGET")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !sc.Commands()[0].Dynamic {
		t.Fatal("expected the command to be flagged dynamic for $TARGET")
	}
}

func TestFromArgvNoSplitting(t *testing.T) {
	sc := FromArgv([]string{"rm", "-rf", "my dir"})
	cmd := sc.Commands()[0]
	if len(cmd.Args) != 3 || cmd.Args[2] != "my dir" {
		t.Fatalf("FromArgv mangled args: %+v", cmd.Args)
	}
}
