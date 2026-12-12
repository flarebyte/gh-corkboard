package board

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flarebyte/gh-corkboard/internal/testrepo"
)

type partialAuditWrite struct {
	auditAppendFile
	restoreErr error
}

func (f partialAuditWrite) Write(data []byte) (int, error) {
	n, err := f.auditAppendFile.Write(data[:len(data)/2])
	return n, errors.Join(io.ErrShortWrite, err)
}

func (f partialAuditWrite) Truncate(length int64) error {
	if f.restoreErr != nil {
		return f.restoreErr
	}
	return f.auditAppendFile.Truncate(length)
}

func TestAuditPartialAppendRecovery(t *testing.T) {
	restoreFailure := errors.New("truncate failed")
	for _, tc := range []struct {
		name       string
		restoreErr error
	}{
		{name: "restored"},
		{name: "restore failed", restoreErr: restoreFailure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, doc := createAuditTestDocument(t)
			name := filepath.Join(dir, boardName, auditPath)
			original, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			replacement := []byte("saved change")
			status := "approved"
			err = WithDocuments(dir, "human:owner", true, func(d *Documents) error {
				d.writeAuditRow = func(file auditAppendFile, row []byte) error {
					return appendAuditRow(partialAuditWrite{file, tc.restoreErr}, row)
				}
				_, err := d.Update(doc.ID, UpdateOptions{Content: &replacement, Status: &status})
				return err
			})
			if !errors.Is(err, io.ErrShortWrite) || !strings.Contains(err.Error(), "change was saved but its audit row could not be recorded") {
				t.Fatalf("missing saved-change and append failure diagnostic: %v", err)
			}
			if tc.restoreErr != nil && (!errors.Is(err, tc.restoreErr) || !strings.Contains(err.Error(), "could not restore audit CSV")) {
				t.Fatalf("missing restoration failure: %v", err)
			}
			data, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			if tc.restoreErr == nil {
				if !bytes.Equal(data, original) {
					t.Fatalf("restored log = %q, want %q", data, original)
				}
			} else {
				if !bytes.HasPrefix(data, original) || len(data) == len(original) {
					t.Fatalf("expected partial append to remain after failed restoration: %q", data)
				}
			}
			if err := WithDocuments(dir, "human:owner", false, func(d *Documents) error {
				saved, _, err := d.selectDocument(doc.ID, "read")
				if err != nil {
					return err
				}
				body, err := d.Get(doc.ID, io.Discard, true)
				if err == nil && (saved.Status != status || body.Content != "saved change\n" || saved.Digest != body.Revision) {
					t.Errorf("document or catalog change did not persist: status %q, body %+v, digest %q", saved.Status, body, saved.Digest)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func createAuditTestDocument(t *testing.T) (string, DocumentMetadata) {
	t.Helper()
	dir := testrepo.New(t)
	const actor = "human:owner"
	if _, err := Init(dir, actor); err != nil {
		t.Fatal(err)
	}
	if err := WithAccess(dir, actor, true, func(a *Access) error { return a.CreateTopic("specs") }); err != nil {
		t.Fatal(err)
	}
	var doc DocumentMetadata
	if err := WithDocuments(dir, actor, true, func(d *Documents) error {
		var err error
		doc, err = d.Create(CreateOptions{Scope: "topic:specs", Name: "audit-test", Format: "md"}, []byte("original"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return dir, doc
}

func TestAuditDeleteWithUnavailableCount(t *testing.T) {
	dir, doc := createAuditTestDocument(t)
	path := filepath.Join(dir, boardName, "topics", "specs", doc.ID+"--audit-test.md")
	if err := os.WriteFile(path, []byte{0xff}, 0600); err != nil {
		t.Fatal(err)
	}
	if err := WithDocuments(dir, "human:owner", true, func(d *Documents) error {
		return d.Delete(doc.ID)
	}); err != nil {
		t.Fatal(err)
	}
	log, err := ReadAuditLog(dir)
	if err != nil || len(log.Entries) != 2 {
		t.Fatalf("history = %+v, error = %v", log, err)
	}
	row := log.Entries[1].Cells
	if row[2] != "delete" || row[3] != doc.ID || row[8] != doc.Status || row[11] != "" {
		t.Fatalf("delete row = %q", row)
	}
}

func TestAuditSnapshotWaitsForWriter(t *testing.T) {
	dir := testrepo.New(t)
	const actor = "human:owner"
	// Initialize via the same entry point as the CLI.
	if _, err := Init(dir, actor); err != nil {
		t.Fatal(err)
	}
	if err := WithAccess(dir, actor, true, func(a *Access) error { return a.CreateTopic("specs") }); err != nil {
		t.Fatal(err)
	}
	// Exercise append after a valid header without a final line terminator.
	if err := os.WriteFile(filepath.Join(dir, boardName, auditPath), []byte(strings.Join(auditHeader, ",")), 0600); err != nil {
		t.Fatal(err)
	}
	type readResult struct {
		log AuditLog
		err error
	}
	result := make(chan readResult, 1)
	err := WithDocuments(dir, actor, true, func(d *Documents) error {
		go func() {
			log, err := ReadAuditLog(dir)
			result <- readResult{log, err}
		}()
		select {
		case got := <-result:
			t.Fatalf("reader returned while writer held lock: %+v", got)
		case <-time.After(100 * time.Millisecond):
		}
		_, err := d.Create(CreateOptions{Scope: "topic:specs", Name: "concurrent", Format: "md"}, []byte("body"))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-result:
		if got.err != nil || len(got.log.Entries) != 1 || got.log.Entries[0].Cells[4] != "concurrent" {
			t.Fatalf("reader did not observe saved row: %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reader did not complete after the writer released the lock")
	}
}

func TestAuditDiffCountBudgetAndShortestPath(t *testing.T) {
	for _, tc := range []struct{ before, after, want string }{
		{"a🙂bc\n", "ab🙂c\n", "2"},
		{"é\n", "e\u0301\n", "3"},
		{"\xff", "valid", ""},
		{strings.Repeat("a", 1001), strings.Repeat("b", 1000), ""},
		{strings.Repeat("a", 1500) + "🙂", strings.Repeat("a", 1500) + "x", "2"},
		{strings.Repeat("a", auditBodyLimit+1), "b", ""},
	} {
		if got := auditDiffCount([]byte(tc.before), []byte(tc.after)); got != tc.want {
			t.Errorf("diff of %d and %d bytes = %q, want %q", len(tc.before), len(tc.after), got, tc.want)
		}
	}
}
