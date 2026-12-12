package auditui

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/flarebyte/gh-corkboard/internal/board"
)

type SnapshotReader func() (board.AuditDashboardSnapshot, error)
type PreviewReader func(string) (board.DocumentPreview, error)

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
	read              SnapshotReader
	baseRows          int
	refreshing        bool
	snapshot          board.AuditDashboardSnapshot
	topics            map[string]Activity
	agents            map[string]Activity
	documents         []documentActivity
	focusID           string
	selectedID        string
	previewReader     PreviewReader
	preview           board.DocumentPreview
	previewError      bool
	previewLoading    bool
	previewVisible    bool
	previewID         string
	previewGeneration uint64
	topicView         Filter
	agentView         Filter
	viewport          viewport.Model
	width             int
	height            int
	status            string
	ready             bool
	quitting          bool
}

type snapshotMsg struct {
	snapshot board.AuditDashboardSnapshot
	err      error
}
type tickMsg time.Time

func New(snapshot board.AuditDashboardSnapshot, read SnapshotReader) tea.Model {
	return NewWithPreview(snapshot, read, nil)
}

func NewWithPreview(snapshot board.AuditDashboardSnapshot, read SnapshotReader, preview PreviewReader) tea.Model {
	m := model{read: read, previewReader: preview, previewVisible: true, baseRows: len(snapshot.Audit.Entries), snapshot: snapshot, viewport: viewport.New(viewport.WithWidth(80), viewport.WithHeight(20))}
	m.recount()
	m.reconcileDocuments()
	return m
}

type previewMsg struct {
	id         string
	generation uint64
	preview    board.DocumentPreview
	err        error
}

func (m *model) loadPreview() tea.Cmd {
	if m.selectedID == "" || m.previewReader == nil {
		return nil
	}
	m.previewGeneration++
	id, generation, reader := m.selectedID, m.previewGeneration, m.previewReader
	m.previewID, m.previewLoading, m.previewError = id, true, false
	m.preview = board.DocumentPreview{}
	return func() tea.Msg {
		preview, err := reader(id)
		return previewMsg{id: id, generation: generation, preview: preview, err: err}
	}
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
		m.viewport.SetWidth(msg.Width)
		m.viewport.SetHeight(max(4, msg.Height-5))
		m.ready = true
		m.viewport.SetContent(m.content())
	case tickMsg:
		if !m.refreshing {
			m.refreshing = true
			return m, tea.Batch(m.refresh(), tea.Tick(5*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) }))
		}
		return m, tea.Tick(5*time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
	case snapshotMsg:
		m.refreshing = false
		if msg.err != nil {
			m.status = "Refresh failed: " + msg.err.Error()
		} else if len(msg.snapshot.Audit.CSV) < len(m.snapshot.Audit.CSV) || !slices.Equal(msg.snapshot.Audit.CSV[:len(m.snapshot.Audit.CSV)], m.snapshot.Audit.CSV) || len(msg.snapshot.Audit.Entries) < len(m.snapshot.Audit.Entries) {
			m.status = "Refresh failed: audit log changed since dashboard launch"
		} else {
			m.snapshot = msg.snapshot
			m.recount()
			m.reconcileDocuments()
			m.status = "Updated " + time.Now().Format("15:04:05")
			cmd := m.loadPreview()
			m.viewport.SetContent(m.content())
			if m.selectedID != "" {
				m.scrollToSelectedPreview()
			}
			return m, cmd
		}
		m.viewport.SetContent(m.content())
	case previewMsg:
		if msg.id == m.selectedID && msg.id == m.previewID && msg.generation == m.previewGeneration {
			m.previewLoading = false
			m.previewError = msg.err != nil
			if msg.err == nil {
				m.preview = msg.preview
			}
			m.viewport.SetContent(m.content())
		}
	case tea.KeyPressMsg:
		switch msg.Keystroke() {
		case "q", "ctrl+c":
			m.quitting = true
			return m, tea.Quit
		case "r":
			if !m.refreshing {
				m.refreshing = true
				return m, m.refresh()
			}
		case "t":
			m.topicView = (m.topicView + 1) % 3
		case "a":
			m.agentView = (m.agentView + 1) % 3
		case "up", "down":
			m.moveDocumentFocus(msg.String() == "down")
		case "enter":
			if m.focusID != "" {
				m.selectedID = m.focusID
			}
			cmd := m.loadPreview()
			m.viewport.SetContent(m.content())
			m.scrollToSelectedPreview()
			return m, cmd
		case "esc":
			m.selectedID = ""
			m.previewGeneration++
			m.previewLoading = false
			m.preview = board.DocumentPreview{}
			m.previewID = ""
		case "p":
			m.previewVisible = !m.previewVisible
			if m.previewVisible && m.selectedID != "" && m.previewID != m.selectedID {
				cmd := m.loadPreview()
				m.viewport.SetContent(m.content())
				m.scrollToSelectedPreview()
				return m, cmd
			}
		case "pgup", "pgdown", "home", "end":
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
		m.viewport.SetContent(m.content())
	}
	return m, nil
}

func (m model) View() tea.View {
	if !m.ready {
		view := tea.NewView("Loading audit dashboard…")
		view.AltScreen = true
		return view
	}
	footer := "t topics  a agents  ↑/↓ move  enter select  p toggle preview  esc clear  r refresh  q quit"
	view := tea.NewView(m.viewport.View() + "\n" + lipgloss.NewStyle().Foreground(lipgloss.Color("8")).Render(footer+"  "+m.status))
	view.AltScreen = true
	return view
}

func (m *model) recount() {
	m.topics, m.agents = make(map[string]Activity), make(map[string]Activity)
	for _, topic := range m.snapshot.Topics {
		m.topics[topic] = Activity{}
	}
	for _, agent := range m.snapshot.Agents {
		m.agents[agent] = Activity{}
	}
	for i, event := range m.snapshot.Audit.Entries {
		if i < m.baseRows {
			continue
		}
		cells := event.Cells
		principalKind, principalName, _ := strings.Cut(cells[1], ":")
		if strings.HasPrefix(cells[7], "topic:") {
			topic := strings.TrimPrefix(cells[7], "topic:")
			if a, configured := m.topics[topic]; configured {
				a.Writes++
				a.Chars += parseCount(cells[11])
				m.topics[topic] = a
			}
			if principalKind == "agent" {
				addAgent(m.agents, "agent:"+principalName, cells[11])
			}
		} else if strings.HasPrefix(cells[7], "agent:") {
			addAgent(m.agents, cells[7], cells[11])
		}
	}
	m.documents = recentDocuments(m.snapshot, m.baseRows)
}

func (m *model) reconcileDocuments() {
	visible := false
	for _, row := range m.documents {
		if row.ID == m.focusID {
			visible = true
			break
		}
	}
	if !visible {
		m.focusID = ""
		if len(m.documents) > 0 {
			m.focusID = m.documents[0].ID
		}
	}
	if m.selectedID != "" {
		visible = false
		for _, row := range m.documents {
			if row.ID == m.selectedID {
				visible = true
				break
			}
		}
		if !visible {
			m.selectedID = ""
			m.previewGeneration++
			m.previewLoading = false
			m.preview = board.DocumentPreview{}
			m.previewID = ""
		}
	}
}

func (m *model) moveDocumentFocus(down bool) {
	if len(m.documents) == 0 {
		return
	}
	index := 0
	for i, row := range m.documents {
		if row.ID == m.focusID {
			index = i
			break
		}
	}
	if down {
		index = min(index+1, len(m.documents)-1)
	} else {
		index = max(index-1, 0)
	}
	m.focusID = m.documents[index].ID
}

func (m *model) scrollToSelectedPreview() {
	for index, line := range strings.Split(m.content(), "\n") {
		if line == "Selected document" {
			m.viewport.SetYOffset(index)
			return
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
	if width < 1 {
		width = 1
	}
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
		name := strings.TrimPrefix(k, "agent:")
		pair := name + " " + glyph(items[k].Writes) + "   "
		pairWidth := lipgloss.Width(pair)
		if line > 0 && line+pairWidth > width {
			out.WriteByte('\n')
			line = 0
		}
		out.WriteString(pair)
		line += pairWidth
	}
	return out.String()
}
func (m model) content() string {
	width := m.width
	if width < 1 {
		width = 80
	}
	selected := renderPreview(m, width)
	return fmt.Sprintf("Topics\n%s\n%s\nAgents\n%s\n%s\nRecent documents\n%s\n%s\n%s\nSelected document\n%s\n%s",
		strings.Repeat("─", width), pairs(m.topics, m.topicView, width), strings.Repeat("─", width), pairs(m.agents, m.agentView, width), strings.Repeat("─", width), renderDocuments(m.documents, m.focusID, width), strings.Repeat("─", width), strings.Repeat("·", width), selected)
}

func Run(input io.Reader, output io.Writer, initial board.AuditDashboardSnapshot, read SnapshotReader, preview PreviewReader) error {
	program := tea.NewProgram(NewWithPreview(initial, read, preview), tea.WithInput(input), tea.WithOutput(output))
	_, err := program.Run()
	return err
}
