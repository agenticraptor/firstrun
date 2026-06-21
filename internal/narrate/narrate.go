// Package narrate turns an analyzed plan into a short, plain-English
// explanation. With no model configured it composes a deterministic summary
// from the plan itself; with a model (Anthropic, OpenAI, or a local Ollama) it
// asks for a friendlier paragraph. Either way it only describes — it never runs
// anything, and it sends only the command text, never your files.
package narrate

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/agenticraptor/firstrun/internal/effect"
	"github.com/agenticraptor/firstrun/internal/llm"
	"github.com/agenticraptor/firstrun/internal/plan"
	"github.com/agenticraptor/firstrun/internal/risk"
)

const systemPrompt = `You are firstrun, a tool that explains an unfamiliar shell command to a cautious user BEFORE they run it.
Given a structured analysis of a command, write a short, plain-English explanation (2-4 sentences) of what it does and what to watch out for.
Be concrete and calm. Do not invent effects that are not in the analysis. Do not tell the user to run it. Never output code fences. Lead with the single most important thing.`

// Model asks the LLM to explain the plan. The caller supplies a ready client.
func Model(ctx context.Context, p *plan.Plan, client llm.Client, maxBytes int) (string, error) {
	prompt := promptFor(p, maxBytes)
	return client.Complete(ctx, llm.Request{
		System:      systemPrompt,
		Prompt:      prompt,
		MaxTokens:   400,
		Temperature: 0.2,
	})
}

// Offline composes a deterministic explanation with no model.
func Offline(p *plan.Plan) string {
	if len(p.Steps) == 0 {
		return "There is nothing to run."
	}
	var b strings.Builder
	if len(p.Steps) == 1 {
		s := p.Steps[0]
		fmt.Fprintf(&b, "%s.", s.Summary)
	} else {
		fmt.Fprintf(&b, "This runs %d commands: ", len(p.Steps))
		parts := make([]string, 0, len(p.Steps))
		for _, s := range p.Steps {
			parts = append(parts, s.Bin)
		}
		_, _ = b.WriteString(strings.Join(parts, ", "))
		_, _ = b.WriteString(".")
	}

	if effs := summarizeEffects(p.AllEffects()); effs != "" {
		_, _ = b.WriteString(" It will ")
		_, _ = b.WriteString(effs)
		_, _ = b.WriteString(".")
	}

	risks := p.AllRisks()
	if high := topRisk(risks); high != "" {
		_, _ = b.WriteString(" Heads up: ")
		_, _ = b.WriteString(high)
	}
	return b.String()
}

func summarizeEffects(effs []effect.Effect) string {
	counts := map[effect.Kind]int{}
	order := []effect.Kind{}
	for _, e := range effs {
		if e.Kind == effect.Exec || e.Kind == effect.Unknown {
			continue
		}
		if counts[e.Kind] == 0 {
			order = append(order, e.Kind)
		}
		counts[e.Kind]++
	}
	if len(order) == 0 {
		return ""
	}
	parts := make([]string, 0, len(order))
	for _, k := range order {
		parts = append(parts, fmt.Sprintf("%s %s", verb(k), noun(k, counts[k])))
	}
	return joinList(parts)
}

func verb(k effect.Kind) string {
	switch k {
	case effect.ReadFile:
		return "read"
	case effect.WriteFile, effect.CreateFile:
		return "write"
	case effect.DeleteFile, effect.DeleteDir:
		return "delete"
	case effect.RenamePath:
		return "move"
	case effect.CreateDir:
		return "create"
	case effect.Chmod:
		return "change permissions on"
	case effect.Chown:
		return "change ownership of"
	case effect.SymLink:
		return "create"
	case effect.Network:
		return "connect to"
	case effect.Privilege:
		return "use"
	case effect.ProcessControl:
		return "signal"
	case effect.PackageInstall:
		return "install"
	case effect.EnvMutate:
		return "change"
	default:
		return "touch"
	}
}

func noun(k effect.Kind, n int) string {
	plural := func(s string) string {
		if n == 1 {
			return "1 " + s
		}
		return fmt.Sprintf("%d %ss", n, s)
	}
	switch k {
	case effect.Network:
		return plural("network target")
	case effect.Privilege:
		return "elevated privileges"
	case effect.PackageInstall:
		return "software"
	case effect.EnvMutate:
		return "environment variables"
	case effect.CreateDir:
		return plural("directory")
	case effect.SymLink:
		return plural("link")
	default:
		return plural("file")
	}
}

func topRisk(flags []risk.Flag) string {
	for _, f := range flags {
		if f.Severity == risk.High {
			return f.Reason
		}
	}
	for _, f := range flags {
		if f.Severity == risk.Warn {
			return f.Reason
		}
	}
	return ""
}

func promptFor(p *plan.Plan, maxBytes int) string {
	var b strings.Builder
	src := redactSecrets(p.Source)
	if maxBytes > 0 && len(src) > maxBytes {
		src = src[:maxBytes] + "…(truncated)"
	}
	fmt.Fprintf(&b, "COMMAND:\n%s\n\nANALYSIS:\n", src)
	for _, s := range p.Steps {
		fmt.Fprintf(&b, "- step %d: %s — %s\n", s.Index+1, redactSecrets(strings.Join(s.Argv, " ")), s.Summary)
		for _, e := range s.Effects {
			line := "    effect: " + e.Kind.Label()
			if e.Target != "" {
				line += " " + e.Target
			}
			if e.Detail != "" {
				line += " (" + e.Detail + ")"
			}
			_, _ = b.WriteString(line + "\n")
		}
		for _, r := range s.Risks {
			fmt.Fprintf(&b, "    risk[%s]: %s\n", r.Severity, r.Reason)
		}
	}
	return b.String()
}

// Secret patterns redacted before any command text is sent to a cloud model.
// firstrun displays the original text to you locally; it only scrubs what
// leaves your machine.
var (
	reAuthHeader = regexp.MustCompile(`(?i)(authorization\s*[:=]\s*)(bearer\s+|basic\s+|token\s+)?[^\s'"]{4,}`)
	reBearer     = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._\-]{8,}`)
	reKeyValue   = regexp.MustCompile(`(?i)(api[_-]?key|access[_-]?key|secret[_-]?key|client[_-]?secret|secret|token|password|passwd|passphrase)(["']?\s*[:=]\s*["']?)[^\s'"]{4,}`)
	reTokens     = []*regexp.Regexp{
		regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
		regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`),
		regexp.MustCompile(`xox[baprs]-[0-9A-Za-z-]{10,}`),
		regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`),
	}
)

// redactSecrets replaces values that look like credentials with "[redacted]".
// It is intentionally conservative — it never alters firstrun's local output,
// only the copy of the command text sent to a narration model.
func redactSecrets(s string) string {
	s = reAuthHeader.ReplaceAllString(s, `${1}${2}[redacted]`)
	s = reBearer.ReplaceAllString(s, `${1}[redacted]`)
	s = reKeyValue.ReplaceAllString(s, `${1}${2}[redacted]`)
	for _, re := range reTokens {
		s = re.ReplaceAllString(s, "[redacted]")
	}
	return s
}

func joinList(parts []string) string {
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	case 2:
		return parts[0] + " and " + parts[1]
	default:
		return strings.Join(parts[:len(parts)-1], ", ") + ", and " + parts[len(parts)-1]
	}
}
