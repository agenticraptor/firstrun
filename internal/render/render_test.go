package render

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/agenticraptor/firstrun/internal/plan"
	"github.com/agenticraptor/firstrun/internal/shell"
)

func samplePlan(t *testing.T) *plan.Plan {
	t.Helper()
	sc, err := shell.Parse("rm -rf /")
	if err != nil {
		t.Fatal(err)
	}
	return plan.Build(sc)
}

func TestParseFormat(t *testing.T) {
	cases := map[string]Format{"": Term, "plain": Plain, "markdown": Markdown, "json": JSON}
	for in, want := range cases {
		got, err := ParseFormat(in)
		if err != nil || got != want {
			t.Fatalf("ParseFormat(%q) = %v, %v", in, got, err)
		}
	}
	if _, err := ParseFormat("nonsense"); err == nil {
		t.Fatal("expected an error for an unknown format")
	}
}

func TestPlainTextRender(t *testing.T) {
	var buf bytes.Buffer
	v := View{Plan: samplePlan(t), Narration: "Deletes everything."}
	if err := v.Write(&buf, Plain); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"firstrun", "What it does", "Risks", "Deletes everything.", "destructive-delete"} {
		if !strings.Contains(out, want) {
			t.Errorf("plain output missing %q\n%s", want, out)
		}
	}
}

func TestJSONRenderIsValid(t *testing.T) {
	var buf bytes.Buffer
	v := View{Plan: samplePlan(t)}
	if err := v.Write(&buf, JSON); err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("JSON output is not valid: %v", err)
	}
	if decoded["max_severity"] != "high" {
		t.Fatalf("max_severity = %v, want high", decoded["max_severity"])
	}
	if decoded["mutates"] != true {
		t.Fatal("mutates should be true for rm -rf /")
	}
}
