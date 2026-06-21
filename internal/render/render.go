// Package render formats an analyzed plan (and an optional live syscall trace)
// for output: a styled terminal view, a plain-text version, Markdown, and
// stable JSON for scripts.
package render

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/agenticraptor/firstrun/internal/effect"
	"github.com/agenticraptor/firstrun/internal/plan"
	"github.com/agenticraptor/firstrun/internal/risk"
	"github.com/agenticraptor/firstrun/internal/trace"
)

// Format selects the output style.
type Format int

// Output formats.
const (
	Term Format = iota
	Plain
	Markdown
	JSON
)

// ParseFormat maps a flag value to a Format.
func ParseFormat(s string) (Format, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "term", "terminal":
		return Term, nil
	case "plain", "text":
		return Plain, nil
	case "markdown", "md":
		return Markdown, nil
	case "json":
		return JSON, nil
	default:
		return Term, fmt.Errorf("unknown format %q (use term, plain, markdown, or json)", s)
	}
}

// View bundles everything renderable about one analysis.
type View struct {
	Plan      *plan.Plan
	Narration string
	Trace     *trace.Result // optional live-trace result
	Color     bool
}

// Write renders the view to w in the requested format.
func (v View) Write(w io.Writer, f Format) error {
	switch f {
	case JSON:
		return v.writeJSON(w)
	case Markdown:
		return v.writeMarkdown(w)
	default:
		return v.writeText(w, f == Term && v.Color)
	}
}

// ---- styles ----

type palette struct {
	title, dim, high, warn, info, ok, eff lipgloss.Style
}

func styles(color bool) palette {
	if !color {
		var p palette
		return p // zero-value styles render plain text
	}
	return palette{
		title: lipgloss.NewStyle().Bold(true),
		dim:   lipgloss.NewStyle().Faint(true),
		high:  lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("9")),
		warn:  lipgloss.NewStyle().Foreground(lipgloss.Color("11")),
		info:  lipgloss.NewStyle().Foreground(lipgloss.Color("12")),
		ok:    lipgloss.NewStyle().Foreground(lipgloss.Color("10")),
		eff:   lipgloss.NewStyle().Foreground(lipgloss.Color("14")),
	}
}

func (p palette) severity(s risk.Severity) lipgloss.Style {
	switch s {
	case risk.High:
		return p.high
	case risk.Warn:
		return p.warn
	default:
		return p.info
	}
}

// ---- text / terminal ----

func (v View) writeText(w io.Writer, color bool) error {
	p := styles(color)
	bw := &errWriter{w: w}

	bw.printf("%s %s\n", p.title.Render("firstrun"), p.dim.Render("· "+oneLine(v.Plan.Source)))

	if v.Narration != "" {
		bw.printf("\n%s\n", wrap(v.Narration, 76))
	}

	bw.printf("\n%s\n", p.title.Render("What it does"))
	if len(v.Plan.Steps) == 0 {
		bw.printf("  (nothing to run)\n")
	}
	for _, s := range v.Plan.Steps {
		marker := "•"
		bw.printf("  %s %s  %s\n", marker, p.eff.Render(joinArgv(s.Argv)), p.dim.Render(s.Summary))
		for _, e := range s.Effects {
			if e.Kind == effect.Exec && len(s.Effects) > 1 {
				continue // the argv line already conveys the exec
			}
			bw.printf("      %s %s\n", p.dim.Render(tag(e.Kind)), effectTarget(e))
		}
	}

	risks := v.Plan.AllRisks()
	if len(risks) > 0 {
		bw.printf("\n%s\n", p.title.Render("Risks"))
		for _, r := range risks {
			label := p.severity(r.Severity).Render(fmt.Sprintf("[%s] %s", strings.ToUpper(r.Severity.String()), r.Label))
			bw.printf("  %s — %s\n", label, r.Reason)
		}
	}

	if v.Trace != nil {
		v.writeTraceText(bw, p)
	}

	for _, warn := range v.Plan.Warnings {
		bw.printf("  %s %s\n", p.dim.Render("note:"), warn)
	}
	return bw.err
}

func (v View) writeTraceText(bw *errWriter, p palette) {
	t := v.Trace
	heading := "Live preview — what it actually tried to do"
	if t.Mode == trace.Observe {
		heading = "Live trace — what it did"
	}
	bw.printf("\n%s\n", p.title.Render(heading))
	if len(t.Events) == 0 {
		bw.printf("  %s\n", p.dim.Render("no notable syscalls observed"))
	}
	for _, e := range t.Events {
		status := ""
		if e.Blocked {
			status = p.ok.Render(" (blocked)")
		}
		line := fmt.Sprintf("  %s %s%s", p.dim.Render(tag(e.Op)), traceTarget(e), status)
		if e.Syscall != "" {
			line += p.dim.Render("  " + e.Syscall)
		}
		bw.printf("%s\n", line)
	}
	if t.Truncated {
		bw.printf("  %s\n", p.dim.Render("… more events not shown"))
	}
	if t.Note != "" {
		bw.printf("  %s %s\n", p.dim.Render("note:"), t.Note)
	}
}

// ---- markdown ----

func (v View) writeMarkdown(w io.Writer) error {
	bw := &errWriter{w: w}
	bw.printf("# firstrun preview\n\n```\n%s\n```\n", v.Plan.Source)
	if v.Narration != "" {
		bw.printf("\n%s\n", v.Narration)
	}
	bw.printf("\n## What it does\n\n")
	for _, s := range v.Plan.Steps {
		bw.printf("- `%s` — %s\n", joinArgv(s.Argv), s.Summary)
		for _, e := range s.Effects {
			if e.Kind == effect.Exec && len(s.Effects) > 1 {
				continue
			}
			bw.printf("  - %s: %s\n", e.Kind.Label(), effectTarget(e))
		}
	}
	if risks := v.Plan.AllRisks(); len(risks) > 0 {
		bw.printf("\n## Risks\n\n")
		for _, r := range risks {
			bw.printf("- **%s** (%s) — %s\n", r.Label, r.Severity, r.Reason)
		}
	}
	if v.Trace != nil {
		bw.printf("\n## Live preview\n\n")
		for _, e := range v.Trace.Events {
			blocked := ""
			if e.Blocked {
				blocked = " _(blocked)_"
			}
			bw.printf("- %s: %s%s\n", e.Op.Label(), traceTarget(e), blocked)
		}
	}
	return bw.err
}

// ---- json ----

type jsonEffect struct {
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type jsonRisk struct {
	Severity string `json:"severity"`
	Label    string `json:"label"`
	Reason   string `json:"reason"`
}

type jsonStep struct {
	Index   int          `json:"index"`
	Argv    []string     `json:"argv"`
	Bin     string       `json:"bin"`
	Summary string       `json:"summary"`
	Known   bool         `json:"known"`
	Effects []jsonEffect `json:"effects,omitempty"`
	Risks   []jsonRisk   `json:"risks,omitempty"`
}

type jsonTraceEvent struct {
	Op      string `json:"op"`
	Target  string `json:"target,omitempty"`
	Syscall string `json:"syscall,omitempty"`
	Blocked bool   `json:"blocked"`
}

type jsonTrace struct {
	Mode      string           `json:"mode"`
	Ran       bool             `json:"ran"`
	ExitCode  int              `json:"exit_code"`
	Truncated bool             `json:"truncated,omitempty"`
	Note      string           `json:"note,omitempty"`
	Events    []jsonTraceEvent `json:"events"`
}

type jsonView struct {
	Source      string     `json:"source"`
	Narration   string     `json:"narration,omitempty"`
	MaxSeverity string     `json:"max_severity"`
	Mutates     bool       `json:"mutates"`
	Steps       []jsonStep `json:"steps"`
	Risks       []jsonRisk `json:"risks,omitempty"`
	Warnings    []string   `json:"warnings,omitempty"`
	Trace       *jsonTrace `json:"trace,omitempty"`
}

func (v View) writeJSON(w io.Writer) error {
	out := jsonView{
		Source:      v.Plan.Source,
		Narration:   v.Narration,
		MaxSeverity: v.Plan.MaxSeverity().String(),
		Mutates:     v.Plan.Mutates(),
		Warnings:    v.Plan.Warnings,
	}
	for _, s := range v.Plan.Steps {
		js := jsonStep{Index: s.Index, Argv: s.Argv, Bin: s.Bin, Summary: s.Summary, Known: s.Known}
		for _, e := range s.Effects {
			js.Effects = append(js.Effects, jsonEffect{Kind: e.Kind.Label(), Target: e.Target, Detail: e.Detail})
		}
		for _, r := range s.Risks {
			js.Risks = append(js.Risks, jsonRisk{Severity: r.Severity.String(), Label: r.Label, Reason: r.Reason})
		}
		out.Steps = append(out.Steps, js)
	}
	for _, r := range v.Plan.AllRisks() {
		out.Risks = append(out.Risks, jsonRisk{Severity: r.Severity.String(), Label: r.Label, Reason: r.Reason})
	}
	if v.Trace != nil {
		jt := &jsonTrace{Mode: v.Trace.Mode.String(), Ran: v.Trace.Ran, ExitCode: v.Trace.ExitCode, Truncated: v.Trace.Truncated, Note: v.Trace.Note}
		for _, e := range v.Trace.Events {
			jt.Events = append(jt.Events, jsonTraceEvent{Op: e.Op.Label(), Target: e.Target, Syscall: e.Syscall, Blocked: e.Blocked})
		}
		out.Trace = jt
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}

// ---- helpers ----

func tag(k effect.Kind) string {
	return fmt.Sprintf("%-9s", k.Label())
}

func effectTarget(e effect.Effect) string {
	t := e.Target
	if t == "" {
		t = "—"
	}
	if e.Detail != "" {
		return fmt.Sprintf("%s  (%s)", t, e.Detail)
	}
	return t
}

func traceTarget(e trace.Event) string {
	if e.Target == "" {
		return "—"
	}
	return e.Target
}

func joinArgv(argv []string) string {
	return strings.Join(argv, " ")
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ; ")
	return strings.TrimSpace(s)
}

func wrap(s string, width int) string {
	words := strings.Fields(s)
	var b strings.Builder
	col := 0
	for i, wd := range words {
		if i > 0 {
			if col+1+len(wd) > width {
				_ = b.WriteByte('\n')
				col = 0
			} else {
				_ = b.WriteByte(' ')
				col++
			}
		}
		_, _ = b.WriteString(wd)
		col += len(wd)
	}
	return b.String()
}

// errWriter accumulates the first write error so render code stays terse.
type errWriter struct {
	w   io.Writer
	err error
}

func (e *errWriter) printf(format string, args ...any) {
	if e.err != nil {
		return
	}
	_, e.err = fmt.Fprintf(e.w, format, args...)
}
