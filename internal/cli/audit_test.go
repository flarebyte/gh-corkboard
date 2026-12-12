package cli

import (
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/flarebyte/gh-corkboard/internal/board"
)

const testAuditHeader = "changed_at,principal,action,id,name,format,schemaId,scope,status,previous_status,changed_fields,characters_changed\n"

func runAudit(t *testing.T, wantCode int, args ...string) (string, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	if code := Run(append([]string{"audit", "log"}, args...), strings.NewReader(""), &out, &stderr); code != wantCode {
		t.Fatalf("exit %d, want %d: stdout %q, stderr %q", code, wantCode, out.String(), stderr.String())
	}
	return out.String(), stderr.String()
}

func TestAuditDocumentLifecycle(t *testing.T) {
	cli, root := updateFixture(t)
	if out, _ := runAudit(t, 0, "--format", "csv"); out != testAuditHeader {
		t.Fatalf("missing audit history: %q", out)
	}
	auditPath := filepath.Join(root, ".gh-corkboard", "audit.csv")
	if _, err := os.Stat(auditPath); !os.IsNotExist(err) {
		t.Fatalf("reading empty history created a log: %v", err)
	}
	cli.run(0, updateAdmin, "", "access", "grant", updateScope, "--to", updateWriter, "--permission", "delete")
	doc := cli.create(updateAdmin, "é", updateScope, "history", "md", "--status", "archived", "--schema", "spec")
	original := cli.readRevision(updateWriter, doc.ID)
	cli.update(updateWriter, doc.ID, "é", "--stdin")
	cli.run(2, updateWriter, "wrong", "doc", "update", doc.ID, "--stdin", "--expect", strings.Repeat("0", 64))
	const patchHead = "--- document\n+++ document\n@@ -1 +1 @@\n"
	cli.patch(updateWriter, doc.ID, original.Revision, patchHead+"-é\n+🙂\n")
	revised := cli.readRevision(updateWriter, doc.ID)
	cli.patch(updateWriter, doc.ID, revised.Revision, patchHead+"-🙂\n+Ω\n")
	cli.update(updateReviewer, doc.ID, "", "--status", "approved", "--review-status", "pass", "--review-comment", "Looks good.")
	// Refresh a drifted digest without logging the direct edit or index maintenance.
	docPath := filepath.Join(root, ".gh-corkboard", "topics", "specs", doc.ID+"--history.spec.md")
	if err := os.WriteFile(docPath, []byte("β\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cli.run(0, updateAdmin, "", "index", "resync")
	cli.run(0, updateWriter, "", "doc", "delete", doc.ID)

	t.Chdir(filepath.Join(root, ".gh-corkboard"))
	out, _ := runAudit(t, 0, "--format", "csv")
	disk, err := os.ReadFile(auditPath)
	if err != nil || out != string(disk) || !strings.HasPrefix(out, testAuditHeader) {
		t.Fatalf("CSV differs from Corkboard file: %q, %v", out, err)
	}
	rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if err != nil || len(rows) != 6 {
		t.Fatalf("history: %q, %v", out, err)
	}
	for i, want := range [][]string{
		{updateAdmin, "create", doc.ID, "history", "md", "spec", updateScope, "archived", "", "", "2"},
		{updateWriter, "update", doc.ID, "history", "md", "spec", updateScope, "draft", "archived", `["status"]`, "2"},
		{updateWriter, "update", doc.ID, "history", "md", "spec", updateScope, "draft", "", `[]`, "2"},
		{updateReviewer, "update", doc.ID, "history", "md", "spec", updateScope, "approved", "draft", `["reviewComments","status"]`, "0"},
		{updateWriter, "delete", doc.ID, "history", "md", "spec", updateScope, "approved", "", "", "2"},
	} {
		if !slices.Equal(rows[i+1][1:], want) {
			t.Errorf("row %d = %q, want %q", i+1, rows[i+1][1:], want)
		}
	}
	table, _ := runAudit(t, 0, "--as", "human:unregistered")
	lines := strings.Split(table, "\n")
	if len(lines) != 7 || !strings.Contains(lines[1], "delete") || !strings.Contains(table, "archived → draft") ||
		!strings.Contains(table, "draft → approved") || !strings.Contains(table, "reviewComments, status") {
		t.Fatalf("table: %s", table)
	}
}

func TestAuditOutputValidation(t *testing.T) {
	t.Chdir(t.TempDir())
	if help, _ := runAudit(t, 0, "--help"); !strings.Contains(help, "--format") {
		t.Fatalf("help: %q", help)
	}
	for _, args := range [][]string{nil, {"audit.csv"}, {"--format", "json"}, {"--json"}} {
		if out, diagnostic := runAudit(t, 2, args...); out != "" || diagnostic == "" {
			t.Fatalf("invalid request produced %q, %q", out, diagnostic)
		}
	}
	_, root := updateFixture(t)
	path := filepath.Join(root, ".gh-corkboard", "audit.csv")
	const suffix = ",human:owner,create,29b4dd81-af57-4c98-b3f0-ff0bf66da7bb,"
	first := "2026-01-01T10:00:00Z" + suffix + "early,md,,topic:specs,draft,,,2\n"
	second := "2026-01-01T11:00:00Z" + suffix + "first-tie,md,,topic:specs,draft,,,2\n"
	third := "2026-01-01T11:00:00.0+00:00" + suffix + "second-tie,md,,topic:specs,draft,,,\n"
	fine := "2026-01-01T11:00:00.0000000001Z" + suffix + "fine,md,,topic:specs,draft,,,2\n"
	finer := "2026-01-01T11:00:00.0000000002Z" + suffix + "finer,md,,topic:specs,draft,,,2\n"
	fineTie := "2026-01-01T11:00:00.00000000010+00:00" + suffix + "fine-tie,md,,topic:specs,draft,,,2\n"
	for _, data := range []string{strings.TrimSuffix(testAuditHeader, "\n"), testAuditHeader, testAuditHeader + first + second + third + fine + finer + fineTie} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if out, _ := runAudit(t, 0, "--format", "csv"); out != data {
			t.Fatalf("CSV: %q", out)
		}
	}
	table, _ := runAudit(t, 0)
	lines := strings.Split(table, "\n")
	for i, name := range []string{"finer", "fine", "fine-tie", "first-tie", "second-tie", "early"} {
		if !slices.Contains(strings.Fields(lines[i+1]), name) {
			t.Fatalf("wrong table order: %s", table)
		}
	}
	for _, invalid := range []string{
		"schema_id\n", testAuditHeader + first + "bad\n",
		testAuditHeader + first + strings.Replace(second, "11:00:00Z", "11:00:00+01:00", 1),
		testAuditHeader + first + "\n", testAuditHeader + first + "\xff",
	} {
		if err := os.WriteFile(path, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		for _, format := range []string{"table", "csv"} {
			if out, diagnostic := runAudit(t, 2, "--format", format); out != "" || !strings.Contains(diagnostic, "audit.csv") {
				t.Fatalf("malformed CSV produced %q, %q", out, diagnostic)
			}
		}
	}
	if got := escapeAuditCell("a\n\t\r\x1b\u202eb"); got != `a\n\t\r\x1b\u202eb` {
		t.Fatalf("escaped cell: %q", got)
	}
}

func TestAuditAppendFailurePreservesSave(t *testing.T) {
	cli, root := updateFixture(t)
	path := filepath.Join(root, ".gh-corkboard", "audit.csv")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	out, diagnostic := cli.run(2, updateWriter, "saved", "doc", "create", "--in", updateScope, "--name", "saved", "--format", "md")
	if out != "" || !strings.Contains(diagnostic, "change was saved but its audit row could not be recorded") {
		t.Fatalf("save failure output: %q, %q", out, diagnostic)
	}
	id := cli.findOne(updateWriter, "--in", updateScope)
	if content := cli.readRevision(updateWriter, id); content.Content != "saved\n" {
		t.Fatalf("document was lost: %+v", content)
	}
	if _, err := board.ReadAuditLog(root); err == nil {
		t.Fatal("expected unreadable audit log to fail")
	}
}
