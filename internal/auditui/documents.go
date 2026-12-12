package auditui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/flarebyte/gh-corkboard/internal/board"
)

const recentDocumentLimit = 10

type documentActivity struct {
	board.AuditDashboardDocument
	Writes    int
	Chars     uint64
	Latest    board.AuditEntry
	Principal string
	position  int
}

func recentDocuments(snapshot board.AuditDashboardSnapshot, baseRows int) []documentActivity {
	byID := make(map[string]documentActivity)
	for i := baseRows; i < len(snapshot.Audit.Entries); i++ {
		event := snapshot.Audit.Entries[i]
		if len(event.Cells) != 12 || event.Cells[2] == "delete" {
			continue
		}
		id := event.Cells[3]
		doc, live := snapshot.Documents[id]
		if !live {
			continue
		}
		activity, exists := byID[id]
		if !exists {
			activity = documentActivity{AuditDashboardDocument: doc, Latest: event, Principal: event.Cells[1], position: i}
		}
		activity.Writes++
		if n, err := strconv.ParseUint(event.Cells[11], 10, 64); err == nil {
			activity.Chars = min(uint64(21), activity.Chars+min(n, uint64(21)))
		}
		if board.CompareAuditTimestamps(event, activity.Latest) < 0 {
			activity.Latest, activity.Principal = event, event.Cells[1]
		}
		byID[id] = activity
	}
	rows := make([]documentActivity, 0, len(byID))
	for _, row := range byID {
		rows = append(rows, row)
	}
	slices.SortStableFunc(rows, func(a, b documentActivity) int {
		if order := board.CompareAuditTimestamps(a.Latest, b.Latest); order != 0 {
			return order
		}
		return a.position - b.position
	})
	return rows[:min(len(rows), recentDocumentLimit)]
}

func characterMark(n uint64) string { return strings.Repeat("▰", band(int(min(n, uint64(21))))) }

func renderDocuments(rows []documentActivity, focused string, width int) string {
	if len(rows) == 0 {
		return "No active documents"
	}
	var out strings.Builder
	for i, row := range rows {
		prefix := "  "
		if row.ID == focused {
			prefix = "> "
		}
		line := fmt.Sprintf("%s%s %s %s %s %s %s", prefix, characterMark(row.Chars), glyph(row.Writes), row.Format, row.Name, row.Scope, row.Principal)
		out.WriteString(truncate(line, width))
		if i < len(rows)-1 {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func truncate(s string, width int) string {
	if width < 1 {
		return ""
	}
	for lipgloss.Width(s) > width {
		_, size := utf8.DecodeLastRuneInString(s)
		if size == 0 {
			break
		}
		s = s[:len(s)-size]
	}
	return s
}
