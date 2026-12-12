package auditui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/flarebyte/gh-corkboard/internal/board"
)

func TestActivityBandBoundaries(t *testing.T) {
	for _, test := range []struct{ count, want int }{
		{0, 0}, {1, 0}, {2, 1}, {3, 2}, {5, 3}, {8, 4}, {13, 5}, {21, 6}, {100, 6},
	} {
		if got := band(test.count); got != test.want+1 {
			t.Errorf("band(%d) = %d, want %d", test.count, got, test.want+1)
		}
	}
}

func TestRecentDocumentsAggregateSortAndBackfill(t *testing.T) {
	snapshot := board.AuditDashboardSnapshot{Documents: map[string]board.AuditDashboardDocument{}}
	for i := 0; i < 12; i++ {
		id := fmt.Sprintf("doc-%02d", i)
		snapshot.Documents[id] = board.AuditDashboardDocument{ID: id, Name: fmt.Sprintf("title-%02d", i), Format: "md", Scope: "topic:testing"}
		event := auditCells("agent:testing", "topic:testing", "3")
		event[0] = time.Date(2026, 12, 12, 0, i, 0, 0, time.UTC).Format(time.RFC3339)
		event[3], event[4] = id, "title"
		snapshot.Audit.Entries = append(snapshot.Audit.Entries, board.AuditEntry{Timestamp: mustTime(t, event[0]), Cells: event})
	}
	update := auditCells("human:owner", "topic:testing", "4")
	update[0], update[3] = "2026-12-12T00:12:00Z", "doc-00"
	snapshot.Audit.Entries = append(snapshot.Audit.Entries, board.AuditEntry{Timestamp: mustTime(t, update[0]), Cells: update})
	deleted := auditCells("agent:testing", "topic:testing", "0")
	deleted[0], deleted[2], deleted[3] = "2026-12-12T00:13:00Z", "delete", "doc-01"
	snapshot.Audit.Entries = append(snapshot.Audit.Entries, board.AuditEntry{Timestamp: mustTime(t, deleted[0]), Cells: deleted})
	rows := recentDocuments(snapshot, 0)
	if len(rows) != 10 || rows[0].ID != "doc-00" || rows[0].Writes != 2 || rows[0].Chars != 7 || rows[0].Principal != "human:owner" {
		t.Fatalf("recent rows = %+v", rows)
	}
	for _, row := range rows {
		if row.ID == "doc-01" {
			t.Fatal("deleted document included")
		}
	}
	if got := renderDocuments(rows, "doc-00", 200); !strings.Contains(got, "> ▰▰▰▰ ▂ md title-00 topic:testing human:owner") || strings.Contains(got, "doc-00") {
		t.Fatalf("render did not use title, activity marks and principal: %s", got)
	}
}

func TestDocumentFocusSelectionAndRefreshReconciliation(t *testing.T) {
	docs := map[string]board.AuditDashboardDocument{"one": {ID: "one", Name: "one", Format: "md", Scope: "topic:testing"}, "two": {ID: "two", Name: "two", Format: "csv", Scope: "agent:testing"}}
	first := auditCells("agent:testing", "topic:testing", "")
	first[3], first[0] = "one", "2026-12-12T00:00:00Z"
	second := auditCells("human:owner", "agent:testing", "5")
	second[3], second[0] = "two", "2026-12-12T00:01:00Z"
	initial := board.AuditDashboardSnapshot{Documents: docs, Audit: board.AuditLog{CSV: []byte("launch")}}
	m := New(initial, nil).(model)
	snapshot := initial
	snapshot.Audit.CSV = []byte("launch + rows")
	snapshot.Audit.Entries = []board.AuditEntry{{Timestamp: mustTime(t, first[0]), Cells: first}, {Timestamp: mustTime(t, second[0]), Cells: second}}
	updatedModel, _ := m.Update(snapshotMsg{snapshot: snapshot})
	m = updatedModel.(model)
	if m.focusID != "two" {
		t.Fatalf("initial focus = %q", m.focusID)
	}
	updatedModel, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = updatedModel.(model)
	if m.focusID != "one" {
		t.Fatalf("up focus = %q", m.focusID)
	}
	updatedModel, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updatedModel.(model)
	if m.selectedID != "one" {
		t.Fatalf("selected = %q", m.selectedID)
	}
	newEvent := first
	newEvent[0] = "2026-12-12T00:02:00Z"
	reordered := snapshot
	reordered.Audit.CSV = []byte("launch + more rows")
	reordered.Audit.Entries = append(slices.Clone(snapshot.Audit.Entries), board.AuditEntry{Timestamp: mustTime(t, newEvent[0]), Cells: newEvent})
	updatedModel, _ = m.Update(snapshotMsg{snapshot: reordered})
	m = updatedModel.(model)
	if m.selectedID != "one" || m.focusID != "one" {
		t.Fatalf("refresh lost UUID selection/focus after reorder: selected=%q focus=%q", m.selectedID, m.focusID)
	}
	updatedModel, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = updatedModel.(model)
	if m.selectedID != "" {
		t.Fatalf("selection not cleared: %q", m.selectedID)
	}
	updatedModel, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updatedModel.(model)
	filtered := reordered
	filtered.Audit.CSV = append(slices.Clone(m.snapshot.Audit.CSV), []byte(" + removal")...)
	filtered.Documents = map[string]board.AuditDashboardDocument{"two": docs["two"]}
	updatedModel, _ = m.Update(snapshotMsg{snapshot: filtered})
	m = updatedModel.(model)
	if m.focusID != "two" {
		t.Fatalf("focus after row removal = %q", m.focusID)
	}
}

func TestPreviewLoadsAsynchronouslyTogglesAndEscapesContent(t *testing.T) {
	doc := board.AuditDashboardDocument{ID: "doc", Name: "note", Format: "md", Scope: "topic:testing"}
	entry := auditCells("human:owner", "topic:testing", "4")
	entry[0], entry[2], entry[3] = "2026-12-12T00:00:00Z", "create", "doc"
	initial := board.AuditDashboardSnapshot{Administrator: "human:owner", Documents: map[string]board.AuditDashboardDocument{"doc": doc}, Audit: board.AuditLog{CSV: []byte("launch")}}
	reader := func(string) (board.DocumentPreview, error) {
		return board.DocumentPreview{Metadata: board.DocumentMetadata{ID: "doc", Name: "note", Format: "md", Scope: "topic:testing", Status: "draft", Description: "line\n\x1b[2J"}, Content: []byte("safe\x1b[2J text")}, nil
	}
	m := NewWithPreview(initial, nil, reader).(model)
	updated := initial
	updated.Audit.CSV = []byte("launch + event")
	updated.Audit.Entries = []board.AuditEntry{{Timestamp: mustTime(t, entry[0]), Cells: entry}}
	modelResult, _ := m.Update(snapshotMsg{snapshot: updated})
	m = modelResult.(model)
	modelResult, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = modelResult.(model)
	if cmd == nil || m.selectedID != "doc" || !m.previewLoading {
		t.Fatalf("selection did not start async preview: model=%+v cmd=%v", m, cmd)
	}
	modelResult, _ = m.Update(cmd())
	m = modelResult.(model)
	view := m.content()
	for _, want := range []string{"gh corkboard --as human:owner doc get doc", "description: line\\n\\u001b[2J", "Latest audit event:", "safe\\u001b[2J text", "status: draft"} {
		if !strings.Contains(view, want) {
			t.Errorf("preview missing %q in %s", want, view)
		}
	}
	modelResult, _ = m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	m = modelResult.(model)
	if m.selectedID != "doc" || m.previewVisible || !strings.Contains(m.content(), "Preview hidden") {
		t.Fatal("p did not hide preview while preserving selection")
	}
	modelResult, _ = m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	m = modelResult.(model)
	if m.selectedID != "doc" || !m.previewVisible {
		t.Fatal("p did not restore preview")
	}
	modelResult, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = modelResult.(model)
	if m.selectedID != "" || strings.Contains(m.content(), "safe\\u001b") {
		t.Fatal("Esc retained stale preview content")
	}
}

func TestPreviewIgnoresSupersededResponse(t *testing.T) {
	docs := map[string]board.AuditDashboardDocument{"one": {ID: "one", Name: "one", Format: "md", Scope: "topic:testing"}, "two": {ID: "two", Name: "two", Format: "md", Scope: "topic:testing"}}
	first := auditCells("agent:testing", "topic:testing", "1")
	first[3], first[0] = "one", "2026-12-12T00:00:00Z"
	second := auditCells("agent:testing", "topic:testing", "1")
	second[3], second[0] = "two", "2026-12-12T00:01:00Z"
	snapshot := board.AuditDashboardSnapshot{Documents: docs, Audit: board.AuditLog{CSV: []byte("launch")}}
	m := NewWithPreview(snapshot, nil, func(id string) (board.DocumentPreview, error) {
		return board.DocumentPreview{Metadata: board.DocumentMetadata{ID: id}, Content: []byte(id)}, nil
	}).(model)
	updated := snapshot
	updated.Audit.CSV = []byte("launch+events")
	updated.Audit.Entries = []board.AuditEntry{{Timestamp: mustTime(t, first[0]), Cells: first}, {Timestamp: mustTime(t, second[0]), Cells: second}}
	result, _ := m.Update(snapshotMsg{snapshot: updated})
	m = result.(model)
	result, oldCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = result.(model)
	result, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = result.(model)
	result, newCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = result.(model)
	result, _ = m.Update(newCmd())
	m = result.(model)
	result, _ = m.Update(oldCmd())
	m = result.(model)
	if m.selectedID != "one" || m.preview.Metadata.ID != "one" {
		t.Fatalf("stale response replaced the latest preview: selected=%s preview=%s", m.selectedID, m.preview.Metadata.ID)
	}
}

func TestRenderCSVPreviewShowsHeaderCompleteRowsAndTruncation(t *testing.T) {
	content := []byte("name,value\nalpha,1\n\"multi\nline\",2\n")
	rendered, truncated, err := renderBody("csv", content, true, 48)
	if err != nil || !truncated {
		t.Fatalf("renderBody truncated=%v err=%v", truncated, err)
	}
	for _, want := range []string{"name", "alpha", "multi\\nline", "value"} {
		if !strings.Contains(rendered, want) {
			t.Errorf("CSV output missing %q: %s", want, rendered)
		}
	}
}

func mustTime(t *testing.T, value string) time.Time {
	t.Helper()
	result, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestFiltersAreIndependentAndAlphabetical(t *testing.T) {
	items := map[string]Activity{
		"zeta":  {Writes: 0},
		"alpha": {Writes: 2},
	}
	if got, want := pairs(items, ShowAll, 80), "alpha ▂   zeta ▁   "; got != want {
		t.Fatalf("all = %q, want %q", got, want)
	}
	if got, want := pairs(items, ShowActive, 80), "alpha ▂   "; got != want {
		t.Fatalf("active = %q, want %q", got, want)
	}
	if got, want := pairs(items, ShowInactive, 80), "zeta ▁   "; got != want {
		t.Fatalf("inactive = %q, want %q", got, want)
	}
}

func TestNewStartsWithInactiveEntitiesAndCountsOnlyNewAuditRows(t *testing.T) {
	initial := board.AuditDashboardSnapshot{
		Topics: []string{"testing", "unused"},
		Agents: []string{"agent:testing", "agent:idle"},
		Audit: board.AuditLog{
			CSV:     []byte("launch snapshot"),
			Entries: []board.AuditEntry{{Cells: auditCells("agent:old", "topic:testing", "4")}},
		},
	}
	m := New(initial, nil).(model)
	if m.topics["testing"].Writes != 0 || m.agents["agent:testing"].Writes != 0 {
		t.Fatalf("pre-launch events counted as activity: topics=%v agents=%v", m.topics, m.agents)
	}
	if m.topics["unused"].Writes != 0 || m.agents["agent:idle"].Writes != 0 {
		t.Fatalf("entities without activity should remain available: topics=%v agents=%v", m.topics, m.agents)
	}

	updated := initial
	updated.Audit.CSV = append(append([]byte(nil), initial.Audit.CSV...), []byte("new row")...)
	updated.Audit.Entries = append(updated.Audit.Entries,
		board.AuditEntry{Cells: auditCells("agent:testing", "topic:testing", "3")},
		board.AuditEntry{Cells: auditCells("agent:testing", "agent:testing", "5")},
	)
	updatedModel, _ := m.Update(snapshotMsg{snapshot: updated})
	m = updatedModel.(model)
	if got := m.topics["testing"]; got.Writes != 1 || got.Chars != 3 {
		t.Fatalf("topic activity = %+v, want one write and three chars", got)
	}
	if got := m.topics["unused"]; got.Writes != 0 {
		t.Fatalf("agent-scoped event counted for topic: %+v", got)
	}
	if got := m.agents["agent:testing"]; got.Writes != 2 || got.Chars != 8 {
		t.Fatalf("agent activity = %+v, want two writes and eight chars", got)
	}
}

func TestRefreshRejectsAuditLogReplacement(t *testing.T) {
	initial := board.AuditDashboardSnapshot{Audit: board.AuditLog{CSV: []byte("launch"), Entries: []board.AuditEntry{{Cells: auditCells("agent:old", "topic:testing", "1")}}}}
	m := New(initial, nil).(model)
	replacement := board.AuditDashboardSnapshot{Audit: board.AuditLog{CSV: []byte("changed"), Entries: []board.AuditEntry{{Cells: auditCells("agent:new", "topic:testing", "1")}}}}
	updatedModel, _ := m.Update(snapshotMsg{snapshot: replacement})
	m = updatedModel.(model)
	if m.snapshot.Audit.CSV[0] != 'l' || m.status != "Refresh failed: audit log changed since dashboard launch" {
		t.Fatalf("replacement log was accepted: status=%q snapshot=%q", m.status, m.snapshot.Audit.CSV)
	}
}

func TestRefreshCannotTruncateActivityAcceptedDuringSession(t *testing.T) {
	initial := board.AuditDashboardSnapshot{
		Topics: []string{"testing"},
		Agents: []string{"agent:testing"},
		Audit: board.AuditLog{
			CSV:     []byte("launch"),
			Entries: []board.AuditEntry{{Cells: auditCells("agent:old", "topic:testing", "1")}},
		},
	}
	m := New(initial, nil).(model)
	appended := initial
	appended.Audit.CSV = []byte("launch + appended")
	appended.Audit.Entries = append(append([]board.AuditEntry(nil), initial.Audit.Entries...), board.AuditEntry{Cells: auditCells("agent:testing", "topic:testing", "2")})
	updated, _ := m.Update(snapshotMsg{snapshot: appended})
	m = updated.(model)
	if got := m.topics["testing"].Writes; got != 1 {
		t.Fatalf("accepted activity count = %d, want 1", got)
	}

	rolledBack, _ := m.Update(snapshotMsg{snapshot: initial})
	m = rolledBack.(model)
	if got := m.topics["testing"].Writes; got != 1 {
		t.Fatalf("activity rolled back to %d writes", got)
	}
	if m.status != "Refresh failed: audit log changed since dashboard launch" {
		t.Fatalf("rollback diagnostic = %q", m.status)
	}
}

func TestRemovedTopicDoesNotHideRegisteredActingAgent(t *testing.T) {
	initial := board.AuditDashboardSnapshot{
		Topics: []string{"testing"},
		Agents: []string{"agent:testing"},
		Audit:  board.AuditLog{CSV: []byte("launch")},
	}
	m := New(initial, nil).(model)
	updatedSnapshot := initial
	updatedSnapshot.Audit.CSV = []byte("launch + event")
	updatedSnapshot.Audit.Entries = []board.AuditEntry{{Cells: auditCells("agent:testing", "topic:removed", "2")}}
	updated, _ := m.Update(snapshotMsg{snapshot: updatedSnapshot})
	m = updated.(model)
	if got := m.agents["agent:testing"]; got.Writes != 1 || got.Chars != 2 {
		t.Fatalf("removed topic erased agent activity: %+v", got)
	}
	if got := m.topics["testing"].Writes; got != 0 {
		t.Fatalf("removed topic received activity: %+v", got)
	}
}

func auditCells(principal, scope, chars string) []string {
	return []string{"2026-12-12T00:00:00Z", principal, "update", "id", "name", "md", "", scope, "draft", "", "[]", chars}
}
