// Package tui renders firstrun's interactive confirmation menu. It is shown
// after the preview, beneath it (no alternate screen), so the plan stays on
// screen while the user picks what to do. The command itself runs outside the
// menu so its output goes straight to the real terminal.
package tui

import (
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/agenticraptor/firstrun/internal/risk"
)

// Action is what the user chose to do.
type Action int

// Possible actions.
const (
	Cancel Action = iota
	RunReal
	LivePreview
	DryRun
)

type item struct {
	label  string
	desc   string
	key    string
	action Action
}

type model struct {
	items  []item
	cursor int
	choice Action
	done   bool
}

var (
	titleStyle  = lipgloss.NewStyle().Bold(true)
	cursorStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("14"))
	descStyle   = lipgloss.NewStyle().Faint(true)
	keyStyle    = lipgloss.NewStyle().Faint(true)
)

// Confirm shows the menu and returns the chosen Action. in is the terminal to
// read keys from (so it works even when stdin is a pipe); nil uses os.Stdin.
// hasPreview controls the "preview under the tracer" entry; hasDryRun the native
// dry-run entry. sev sets a safe default cursor position for risky commands.
func Confirm(in *os.File, hasPreview, hasDryRun bool, sev risk.Severity) (Action, error) {
	items := []item{{"Run it for real", "execute the command now", "r", RunReal}}
	if hasPreview {
		items = append(items, item{"Preview under the tracer", "run it safely — every change is blocked and recorded", "p", LivePreview})
	}
	if hasDryRun {
		items = append(items, item{"Use the command's own dry-run", "let the tool simulate without firstrun", "d", DryRun})
	}
	items = append(items, item{"Cancel", "do nothing", "q", Cancel})

	cursor := 0
	if sev >= risk.High && hasPreview {
		cursor = 1 // default to the safe preview for risky commands
	}

	m := model{items: items, cursor: cursor, choice: Cancel}
	var progOpts []tea.ProgramOption
	if in != nil {
		progOpts = append(progOpts, tea.WithInput(in))
	}
	p := tea.NewProgram(m, progOpts...)
	out, err := p.Run()
	if err != nil {
		return Cancel, err
	}
	return out.(model).choice, nil
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	switch s := key.String(); s {
	case "ctrl+c", "q", "esc":
		m.choice, m.done = Cancel, true
		return m, tea.Quit
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < len(m.items)-1 {
			m.cursor++
		}
	case "enter", " ":
		m.choice, m.done = m.items[m.cursor].action, true
		return m, tea.Quit
	default:
		for _, it := range m.items {
			if s == it.key {
				m.choice, m.done = it.action, true
				return m, tea.Quit
			}
		}
	}
	return m, nil
}

func (m model) View() string {
	if m.done {
		return ""
	}
	var b strings.Builder
	_, _ = b.WriteString("\n" + titleStyle.Render("What now?") + "\n")
	for i, it := range m.items {
		cursor := "  "
		label := it.label
		if i == m.cursor {
			cursor = cursorStyle.Render("▸ ")
			label = cursorStyle.Render(label)
		}
		fmt.Fprintf(&b, "%s%s  %s  %s\n", cursor, label, keyStyle.Render("["+it.key+"]"), descStyle.Render(it.desc))
	}
	_, _ = b.WriteString(descStyle.Render("↑/↓ move · enter confirm · q cancel") + "\n")
	return b.String()
}
