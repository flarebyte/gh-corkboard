package auditui

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/flarebyte/gh-corkboard/internal/board"
)

type SnapshotReader func() (board.AuditDashboardSnapshot, error)

type Filter int

const (
	ShowAll Filter = iota
	ShowActive
	ShowInactive
)

type Activity struct {
	Writes   int
	Chars    int
	HasChars bool
}

type model struct {
	read      SnapshotReader
	baseline  time.Time
	snapshot  board.AuditDashboardSnapshot
	topics    map[string]Activity
	agents    map[string]Activity
	topicView Filter
	agentView Filter
	viewport  viewport.Model
	width     int
	height    int
	status    string
	ready     bool
	quitting  bool
}

type snapshotMsg struct {
	snapshot board.AuditDashboardSnapshot
	err      error
}
type tickMsg time.Time

func New(snapshot board.AuditDashboardSnapshot, read SnapshotReader) tea.Model {
	return model{read: read, baseline: time.Now(), snapshot: snapshot, topics: map[string]Activity{}, agents: map[string]Activity{}, viewport: viewport.New(80, 20)}
}

func (m model) Init() tea.Cmd {
	return tea.Tick(5*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}
func (m model) refresh() tea.Cmd {
	return func() tea.Msg { s, err := m.read(); return snapshotMsg{s, err} }
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.viewport.Width, m.viewport.Height = msg.Width, max(4, msg.Height-5)
		m.ready = true
		m.viewport.SetContent(m.content())
	case tickMsg:
		return m, tea.Batch(m.refresh(), tea.Tick(5*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) }))
	case snapshotMsg:
		if msg.err != nil {
			m.status = "Refresh failed: " + msg.err.Error()
		} else {
			m.snapshot = msg.snapshot
			m.recount()
			m.status = "Updated " + time.Now().Format("15:04:05")
		}
		m.viewport.SetContent(m.content())
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			m.quitting = true
			return m, tea.Quit
		case "r":
			return m, m.refresh()
		case "t":
			m.topicView = (m.topicView + 1) % 3
		case "a":
			m.agentView = (m.agentView + 1) % 3
		case "up", "down", "pgup", "pgdown", "home", "end":
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
		m.viewport.SetContent(m.content())
	}
	return m, nil
}

func (m model) View() string {
	if !m.ready {
		return "Loading audit dashboard…"
	}
	footer := "t topics  a agents  r refresh  q quit"
	return m.viewport.View() + "\n" + lipgloss.NewStyle().Foreground(lipgloss.Color("8")).Render(footer+"  "+m.status)
}

func (m *model) recount() {
	m.topics, m.agents = make(map[string]Activity), make(map[string]Activity)
	for _, topic := range m.snapshot.Topics {
		m.topics[topic] = Activity{}
	}
	for _, agent := range m.snapshot.Agents {
		m.agents[agent] = Activity{}
	}
	for _, event := range m.snapshot.Audit.Entries {
		if event.Timestamp.Before(m.baseline) {
			continue
		}
		cells := event.Cells
		principalKind, principalName, _ := strings.Cut(cells[1], ":")
		if strings.HasPrefix(cells[7], "topic:") {
			topic := strings.TrimPrefix(cells[7], "topic:")
			a := m.topics[topic]
			a.Writes++
			a.Chars += parseCount(cells[11])
			m.topics[topic] = a
			if principalKind == "agent" {
				addAgent(m.agents, principalName, cells[11])
			}
		} else if strings.HasPrefix(cells[7], "agent:") {
			addAgent(m.agents, strings.TrimPrefix(cells[7], "agent:"), cells[11])
		}
	}
}

func addAgent(agents map[string]Activity, name, chars string) {
	a, ok := agents[name]
	if !ok {
		return
	}
	a.Writes++
	a.Chars += parseCount(chars)
	agents[name] = a
}
func parseCount(s string) int { var n int; _, _ = fmt.Sscan(s, &n); return n }
func band(n int) int {
	limits := []int{2, 3, 5, 8, 13, 21}
	index := slices.IndexFunc(limits, func(limit int) bool { return n < limit })
	if index < 0 {
		return len(limits) + 1
	}
	return index + 1
}
func glyph(n int) string {
	return []string{"▁", "▂", "▃", "▄", "▅", "▆", "▇"}[min(6, band(n)-1)]
}
func pairs(items map[string]Activity, filter Filter, width int) string {
	keys := make([]string, 0, len(items))
	for k := range items {
		a := items[k]
		active := a.Writes > 0
		if filter == ShowActive && !active || filter == ShowInactive && active {
			continue
		}
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var out strings.Builder
	line := 0
	for _, k := range keys {
		pair := k + " " + glyph(items[k].Writes) + "   "
		if line > 0 && line+len(pair) > width {
			out.WriteByte('\n')
			line = 0
		}
		out.WriteString(pair)
		line += len(pair)
	}
	return out.String()
}
func (m model) content() string {
	width := max(30, m.width)
	return fmt.Sprintf("Topics\n%s\n%s\nAgents\n%s\n%s\nRecent documents\n%s\n%s\nSelected document\n%s\n%s",
		strings.Repeat("─", width), pairs(m.topics, m.topicView, width), strings.Repeat("─", width), pairs(m.agents, m.agentView, width), strings.Repeat("─", width), strings.Repeat("─", width), "Document previews are available in the next milestone.", m.snapshot.Administrator)
}

func Run(input io.Reader, output io.Writer, initial board.AuditDashboardSnapshot, read SnapshotReader) error {
	program := tea.NewProgram(New(initial, read), tea.WithInput(input), tea.WithOutput(output), tea.WithAltScreen())
	_, err := program.Run()
	return err
}
