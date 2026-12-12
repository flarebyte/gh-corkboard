package auditui

import (
	"testing"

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
