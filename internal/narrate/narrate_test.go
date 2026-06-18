package narrate

import (
	"strings"
	"testing"

	"github.com/agenticraptor/firstrun/internal/plan"
	"github.com/agenticraptor/firstrun/internal/shell"
)

func TestRedactSecrets(t *testing.T) {
	cases := []struct {
		in       string
		mustHide string
	}{
		{`curl -H "Authorization: Bearer sk-abc123def456ghi" https://x`, "sk-abc123def456ghi"},
		{`curl -H "Authorization: token ghp_0123456789abcdef0123" https://x`, "ghp_0123456789abcdef0123"},
		{`export API_KEY=AKIAIOSFODNN7EXAMPLE`, "AKIAIOSFODNN7EXAMPLE"},
		{`run --password=hunter2secret`, "hunter2secret"},
		{`token=abcd1234efgh5678`, "abcd1234efgh5678"},
	}
	for _, c := range cases {
		got := redactSecrets(c.in)
		if strings.Contains(got, c.mustHide) {
			t.Errorf("redactSecrets(%q) leaked %q: %q", c.in, c.mustHide, got)
		}
		if !strings.Contains(got, "[redacted]") {
			t.Errorf("redactSecrets(%q) = %q, expected a [redacted] marker", c.in, got)
		}
	}
}

func TestRedactLeavesOrdinaryTextAlone(t *testing.T) {
	in := "rm -rf ./build && npm install"
	if got := redactSecrets(in); got != in {
		t.Errorf("ordinary command was altered: %q -> %q", in, got)
	}
}

func TestOfflineNarrationMentionsRisk(t *testing.T) {
	sc, _ := shell.Parse("rm -rf /")
	out := Offline(plan.Build(sc))
	if out == "" {
		t.Fatal("expected a non-empty offline narration")
	}
	if !strings.Contains(strings.ToLower(out), "delete") {
		t.Errorf("offline narration should mention deletion: %q", out)
	}
}
