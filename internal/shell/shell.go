// Package shell parses a shell command or script into a structured,
// inspectable form using the mvdan.cc/sh parser. It preserves pipelines (so a
// downloader piped into an interpreter can be recognized) and captures
// redirections, background execution, and whether each word is fully static or
// depends on a variable/substitution that firstrun cannot see ahead of time.
//
// It never executes anything; it only reads syntax.
package shell

import (
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Redirect is an I/O redirection attached to a command, e.g. `> out.txt`.
type Redirect struct {
	Op     string // ">", ">>", "<", "2>", "&>", "<<", etc.
	Target string // the target word (may be a placeholder if dynamic)
}

// Writes reports whether the redirection writes to its target file.
func (r Redirect) Writes() bool {
	switch r.Op {
	case ">", ">>", "&>", ">&", "1>", "2>", "1>>", "2>>", ">|":
		return true
	}
	return false
}

// Command is a single simple command (argv plus its redirections).
type Command struct {
	Args      []string   // the command and its arguments, best-effort literal
	Redirects []Redirect // attached redirections
	Dynamic   bool       // true if any word depended on a variable/substitution
}

// Bin returns the command name (argv[0]) or "" if empty.
func (c Command) Bin() string {
	if len(c.Args) == 0 {
		return ""
	}
	return c.Args[0]
}

// Pipeline is a sequence of commands connected by `|`. A bare command is a
// pipeline of length one.
type Pipeline struct {
	Commands   []Command
	Background bool
}

// Script is the parsed result: an ordered list of pipelines plus any warnings
// that came up while parsing (e.g. constructs firstrun flattened).
type Script struct {
	Raw       string
	Pipelines []Pipeline
	Warnings  []string
}

// Commands returns every command across all pipelines, in order.
func (s *Script) Commands() []Command {
	var out []Command
	for _, p := range s.Pipelines {
		out = append(out, p.Commands...)
	}
	return out
}

// FromArgv builds a Script from an already-split argument vector (the common
// case where the user typed `firstrun rm -rf build`). No shell parsing or word
// splitting is applied, so quoting is exactly as the shell handed it to us.
func FromArgv(argv []string) *Script {
	cmd := Command{Args: append([]string(nil), argv...)}
	return &Script{
		Raw:       strings.Join(argv, " "),
		Pipelines: []Pipeline{{Commands: []Command{cmd}}},
	}
}

// Parse parses shell source (a one-liner, a -c string, or a whole script read
// from a file or stdin) into a Script. It returns an error only when the source
// is not valid shell syntax.
func Parse(src string) (*Script, error) {
	f, err := syntax.NewParser().Parse(strings.NewReader(src), "")
	if err != nil {
		return nil, err
	}
	sc := &Script{Raw: src}
	for _, stmt := range f.Stmts {
		sc.walkStmt(stmt)
	}
	return sc, nil
}

// walkStmt descends a statement, appending one Pipeline per top-level command
// sequence. Logical operators (&&, ||) and sequencing (;) split into separate
// pipelines; `|` keeps commands together in one pipeline.
func (s *Script) walkStmt(stmt *syntax.Stmt) {
	if stmt == nil {
		return
	}
	switch cmd := stmt.Cmd.(type) {
	case *syntax.CallExpr:
		if c, ok := toCommand(stmt, cmd); ok {
			s.Pipelines = append(s.Pipelines, Pipeline{
				Commands:   []Command{c},
				Background: stmt.Background,
			})
		}
	case *syntax.BinaryCmd:
		s.walkBinary(stmt, cmd)
	case *syntax.Subshell:
		s.note("subshell flattened for analysis")
		for _, st := range cmd.Stmts {
			s.walkStmt(st)
		}
	case *syntax.Block:
		for _, st := range cmd.Stmts {
			s.walkStmt(st)
		}
	case *syntax.IfClause:
		s.note("conditional flattened: every branch is analyzed")
		s.walkBlock(cmd.Cond)
		s.walkBlock(cmd.Then)
		if cmd.Else != nil {
			s.walkStmt(&syntax.Stmt{Cmd: cmd.Else})
		}
	case *syntax.ForClause:
		s.note("loop flattened: the body is analyzed once")
		s.walkBlock(cmd.Do)
	case *syntax.WhileClause:
		s.note("loop flattened: the body is analyzed once")
		s.walkBlock(cmd.Do)
	case *syntax.FuncDecl:
		if cmd.Body != nil {
			s.walkStmt(cmd.Body)
		}
	default:
		// Unhandled construct (case, etc.) — record nothing rather than guess.
	}
}

func (s *Script) walkBlock(stmts []*syntax.Stmt) {
	for _, st := range stmts {
		s.walkStmt(st)
	}
}

// walkBinary handles `|`, `&&`, and `||`. A pipe chain becomes a single
// Pipeline; logical operators recurse into independent pipelines.
func (s *Script) walkBinary(stmt *syntax.Stmt, b *syntax.BinaryCmd) {
	if b.Op == syntax.Pipe || b.Op == syntax.PipeAll {
		var cmds []Command
		collectPipe(stmt, b, &cmds, s)
		if len(cmds) > 0 {
			s.Pipelines = append(s.Pipelines, Pipeline{Commands: cmds, Background: stmt.Background})
		}
		return
	}
	// Logical &&/|| — independent pipelines.
	s.walkStmt(b.X)
	s.walkStmt(b.Y)
}

// collectPipe flattens a left-nested pipe chain into cmds, in left-to-right
// order, descending into nested binaries as needed.
func collectPipe(_ *syntax.Stmt, b *syntax.BinaryCmd, cmds *[]Command, s *Script) {
	appendSide := func(st *syntax.Stmt) {
		if st == nil {
			return
		}
		switch c := st.Cmd.(type) {
		case *syntax.CallExpr:
			if cmd, ok := toCommand(st, c); ok {
				*cmds = append(*cmds, cmd)
			}
		case *syntax.BinaryCmd:
			if c.Op == syntax.Pipe || c.Op == syntax.PipeAll {
				collectPipe(st, c, cmds, s)
			} else {
				s.walkStmt(st)
			}
		default:
			s.walkStmt(st)
		}
	}
	appendSide(b.X)
	appendSide(b.Y)
}

// toCommand converts a CallExpr into a Command, returning ok=false for
// assignment-only statements (e.g. `FOO=bar`) that run no program.
func toCommand(stmt *syntax.Stmt, call *syntax.CallExpr) (Command, bool) {
	if len(call.Args) == 0 {
		return Command{}, false
	}
	var c Command
	for _, w := range call.Args {
		lit, static := wordLiteral(w)
		c.Args = append(c.Args, lit)
		if !static {
			c.Dynamic = true
		}
	}
	for _, rd := range stmt.Redirs {
		op := rd.Op.String()
		tgt, static := wordLiteral(rd.Word)
		if !static {
			c.Dynamic = true
		}
		c.Redirects = append(c.Redirects, Redirect{Op: op, Target: tgt})
	}
	return c, true
}

// wordLiteral extracts the literal text of a word, returning static=false if
// any part depends on a variable, command substitution, or arithmetic that
// firstrun cannot resolve without running the shell.
func wordLiteral(w *syntax.Word) (string, bool) {
	if w == nil {
		return "", true
	}
	var b strings.Builder
	static := true
	for _, part := range w.Parts {
		switch p := part.(type) {
		case *syntax.Lit:
			_, _ = b.WriteString(p.Value)
		case *syntax.SglQuoted:
			_, _ = b.WriteString(p.Value)
		case *syntax.DblQuoted:
			for _, inner := range p.Parts {
				switch ip := inner.(type) {
				case *syntax.Lit:
					_, _ = b.WriteString(ip.Value)
				case *syntax.ParamExp:
					_, _ = b.WriteString(paramText(ip))
					static = false
				case *syntax.CmdSubst:
					_, _ = b.WriteString("$(…)")
					static = false
				default:
					static = false
				}
			}
		case *syntax.ParamExp:
			_, _ = b.WriteString(paramText(p))
			static = false
		case *syntax.CmdSubst:
			_, _ = b.WriteString("$(…)")
			static = false
		case *syntax.ArithmExp:
			_, _ = b.WriteString("$((…))")
			static = false
		default:
			static = false
		}
	}
	return b.String(), static
}

func paramText(p *syntax.ParamExp) string {
	if p == nil || p.Param == nil {
		return "$?"
	}
	return "$" + p.Param.Value
}

func (s *Script) note(msg string) {
	for _, w := range s.Warnings {
		if w == msg {
			return
		}
	}
	s.Warnings = append(s.Warnings, msg)
}
