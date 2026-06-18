// Package plan assembles a full, inspectable preview of a command or script:
// for every step it records what runs, a plain-English summary, the predicted
// effects, and the risk flags. A Plan is what firstrun renders, narrates, and
// asks you to confirm before anything executes.
package plan

import (
	"github.com/agenticraptor/firstrun/internal/catalog"
	"github.com/agenticraptor/firstrun/internal/effect"
	"github.com/agenticraptor/firstrun/internal/risk"
	"github.com/agenticraptor/firstrun/internal/shell"
)

// Step is one command in the plan, with everything firstrun figured out about it.
type Step struct {
	Index      int
	Argv       []string
	Bin        string
	Summary    string
	Known      bool
	Background bool
	Dynamic    bool
	Redirects  []shell.Redirect
	Effects    []effect.Effect
	Risks      []risk.Flag
	PipelineID int
}

// Plan is the analyzed command/script.
type Plan struct {
	Source   string
	Steps    []Step
	Warnings []string
}

// Build analyzes a parsed script into a Plan.
func Build(sc *shell.Script) *Plan {
	p := &Plan{Source: sc.Raw, Warnings: sc.Warnings}
	idx := 0
	for pid, pl := range sc.Pipelines {
		pipeFlags := risk.Pipeline(pl)
		for _, cmd := range pl.Commands {
			effs := effect.Derive(cmd.Args)
			// Redirections that write are effects too.
			for _, r := range cmd.Redirects {
				if r.Writes() {
					effs = append(effs, effect.Effect{Kind: effect.WriteFile, Target: r.Target, Detail: "output redirection (" + r.Op + ")"})
				}
			}
			risks := risk.Command(cmd, effs)
			if len(pl.Commands) > 1 {
				risks = append(risks, pipeFlags...)
			}
			step := Step{
				Index:      idx,
				Argv:       cmd.Args,
				Bin:        cmd.Bin(),
				Summary:    catalog.Summary(cmd.Bin()),
				Known:      catalog.Known(cmd.Bin()),
				Background: pl.Background,
				Dynamic:    cmd.Dynamic,
				Redirects:  cmd.Redirects,
				Effects:    effs,
				Risks:      dedupeFlags(risks),
				PipelineID: pid,
			}
			p.Steps = append(p.Steps, step)
			idx++
		}
	}
	return p
}

// AllRisks returns every risk flag across all steps, highest severity first.
func (p *Plan) AllRisks() []risk.Flag {
	var out []risk.Flag
	for _, s := range p.Steps {
		out = append(out, s.Risks...)
	}
	return dedupeFlags(out)
}

// AllEffects returns every effect across all steps.
func (p *Plan) AllEffects() []effect.Effect {
	var out []effect.Effect
	for _, s := range p.Steps {
		out = append(out, s.Effects...)
	}
	return out
}

// MaxSeverity returns the most severe risk in the plan.
func (p *Plan) MaxSeverity() risk.Severity {
	return risk.Max(p.AllRisks())
}

// Mutates reports whether any step is predicted to change state on the machine.
func (p *Plan) Mutates() bool {
	for _, e := range p.AllEffects() {
		if e.Kind.Mutating() {
			return true
		}
	}
	return false
}

func dedupeFlags(flags []risk.Flag) []risk.Flag {
	seen := map[string]bool{}
	out := make([]risk.Flag, 0, len(flags))
	// Emit High first, then Warn, then Info, preserving order within a tier.
	for _, want := range []risk.Severity{risk.High, risk.Warn, risk.Info} {
		for _, f := range flags {
			if f.Severity != want {
				continue
			}
			key := f.Label + "|" + f.Reason
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, f)
		}
	}
	return out
}
