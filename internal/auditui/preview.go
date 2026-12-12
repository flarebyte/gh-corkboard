package auditui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/flarebyte/gh-corkboard/internal/docformat"
)

const previewRowLimit = 21

func renderPreview(m model, width int) string {
	if !m.previewVisible {
		return "Preview hidden (press p to show)"
	}
	if m.selectedID == "" {
		return "Select a document to preview"
	}
	doc, ok := m.snapshot.Documents[m.selectedID]
	if !ok {
		return "Document unavailable"
	}
	command := fmt.Sprintf("gh corkboard --as %s doc get %s", m.snapshot.Administrator, doc.ID)
	lines := []string{truncateCells(escapeTerminal(command), width)}
	metadata := m.preview.Metadata
	if m.previewID == m.selectedID && !m.previewError && (m.previewLoading || metadata.ID != "") {
		lines = append(lines, "Current metadata:")
		fields := []struct{ key, value string }{
			{"id", metadata.ID}, {"name", metadata.Name}, {"format", metadata.Format}, {"schemaId", metadata.SchemaID}, {"scope", metadata.Scope}, {"status", metadata.Status},
			{"description", metadata.Description}, {"milestone", metadata.Milestone}, {"concept", metadata.Concept}, {"assignee", metadata.Assignee},
		}
		for _, field := range fields {
			if field.value != "" {
				lines = append(lines, truncateCells(escapeTerminal(field.key+": "+field.value), width))
			}
		}
		authors := make([]string, 0, len(metadata.Reviews))
		for author := range metadata.Reviews {
			authors = append(authors, author)
		}
		slices.Sort(authors)
		for _, author := range authors {
			review := metadata.Reviews[author]
			value := author + " review: " + review.Status + " — " + review.Comment
			if review.Locator != "" {
				value += " (locator: " + review.Locator + ")"
			}
			lines = append(lines, truncateCells(escapeTerminal(value), width))
		}
		if row := activityFor(m.documents, m.selectedID); row != nil {
			latest := strings.Split(renderLatest(row.Latest.Cells), "\n")
			for i := range latest {
				latest[i] = truncateCells(latest[i], width)
			}
			lines = append(lines, strings.Join(latest, "\n"))
		}
	} else if m.previewLoading {
		lines = append(lines, "Loading document…")
	} else if m.previewError {
		lines = append(lines, "Document unavailable")
	}
	lines = append(lines, strings.Repeat("·", max(1, width)))
	if m.previewLoading {
		lines = append(lines, "Loading preview…")
	} else if m.previewError {
		lines = append(lines, "Preview unavailable")
	} else if m.previewID == m.selectedID && metadata.ID != "" {
		body, truncated, err := renderBody(metadata.Format, m.preview.Content, m.preview.Truncated, width)
		if err != nil {
			lines = append(lines, "Preview unavailable")
		} else {
			lines = append(lines, body)
			if truncated {
				lines = append(lines, "… preview truncated; use the command above for the complete document")
			}
		}
	}
	return strings.Join(lines, "\n")
}

func activityFor(rows []documentActivity, id string) *documentActivity {
	for i := range rows {
		if rows[i].ID == id {
			return &rows[i]
		}
	}
	return nil
}

func renderLatest(cells []string) string {
	if len(cells) != 12 {
		return "Latest audit event: unavailable"
	}
	values := []string{"Latest audit event:", "changed_at: " + cells[0], "principal: " + cells[1], "action: " + cells[2], "status: " + cells[8]}
	if cells[9] != "" {
		values = append(values, "previous_status: "+cells[9])
	}
	if cells[10] != "" {
		values = append(values, "changed_fields: "+cells[10])
	}
	if cells[11] != "" {
		values = append(values, "characters_changed: "+cells[11])
	}
	for i := range values {
		values[i] = escapeTerminal(values[i])
	}
	return strings.Join(values, "\n")
}

func renderBody(format string, content []byte, initiallyTruncated bool, width int) (string, bool, error) {
	if format == "csv" {
		table, rowTruncated, err := docformat.ParseCSVPreview(content, previewRowLimit, initiallyTruncated)
		if err != nil {
			return "", false, err
		}
		if table.Columns == nil {
			return "CSV header exceeds preview limit", true, nil
		}
		rows := append([][]string{table.Columns}, table.Rows...)
		return renderCSVRows(rows, width), initiallyTruncated || rowTruncated, nil
	}
	text := string(content)
	lines := strings.Split(text, "\n")
	lineLimit := previewRowLimit - 1
	truncated := initiallyTruncated || len(lines) > lineLimit
	if len(lines) > lineLimit {
		lines = lines[:lineLimit]
	}
	for i := range lines {
		lines[i] = truncateCells(escapeTerminal(strings.TrimSuffix(lines[i], "\r")), width)
	}
	return strings.Join(lines, "\n"), truncated, nil
}

func renderCSVRows(rows [][]string, width int) string {
	if len(rows) == 0 {
		return ""
	}
	columns := len(rows[0])
	columnWidth := max(4, width/max(1, columns)-1)
	var out strings.Builder
	for rowIndex, row := range rows {
		cells := make([]string, columns)
		for col := range cells {
			value := ""
			if col < len(row) {
				value = strings.ReplaceAll(strings.ReplaceAll(row[col], "\r", "\\r"), "\n", "\\n")
			}
			cells[col] = truncateCells(escapeTerminal(value), columnWidth)
		}
		if rowIndex == 1 {
			out.WriteString(strings.Repeat("─", min(width, columns*columnWidth+columns-1)))
			out.WriteByte('\n')
		}
		out.WriteString(strings.Join(cells, " │ "))
		if rowIndex < len(rows)-1 {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func escapeTerminal(value string) string {
	var out strings.Builder
	for _, r := range value {
		switch {
		case r == '\n':
			out.WriteString(`\n`)
		case r == '\r':
			out.WriteString(`\r`)
		case r == '\t':
			out.WriteString(`\t`)
		case unicode.IsControl(r) || unicode.In(r, unicode.Bidi_Control) || r == '\u2028' || r == '\u2029':
			out.WriteString(fmt.Sprintf("\\u%04x", r))
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}

func truncateCells(value string, width int) string {
	if width < 1 {
		return ""
	}
	if lipgloss.Width(value) <= width {
		return value
	}
	var out strings.Builder
	used := 0
	for _, r := range value {
		runeWidth := lipgloss.Width(string(r))
		if used+runeWidth > max(0, width-1) {
			break
		}
		out.WriteRune(r)
		used += runeWidth
	}
	return out.String() + "…"
}
