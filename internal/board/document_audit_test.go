package board

import (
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
	*os.File
	restoreErr error
}

func (f partialAuditWrite) Write(data []byte) (int, error) {
	n, err := f.File.Write(data[:len(data)/2])
	return n, errors.Join(io.ErrShortWrite, err)
}

func (f partialAuditWrite) Truncate(length int64) error {
	if f.restoreErr != nil {
		return f.restoreErr
	}
	return f.File.Truncate(length)
}

func TestAuditPartialAppendRecovery(t *testing.T) {
	const original = "previous contents\n"
	for _, restoreErr := range []error{nil, errors.New("truncate failed")} {
		name := filepath.Join(t.TempDir(), auditPath)
		if err := os.WriteFile(name, []byte(original), 0600); err != nil {
			t.Fatal(err)
		}
		file, err := os.OpenFile(name, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		err = appendAuditRow(partialAuditWrite{file, restoreErr}, []byte("incomplete row\n"))
		if closeErr := file.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if !errors.Is(err, io.ErrShortWrite) {
			t.Fatalf("missing append failure: %v", err)
		}
		if restoreErr != nil {
			if !errors.Is(err, restoreErr) || !strings.Contains(err.Error(), "could not restore audit CSV") {
				t.Fatalf("missing restoration failure: %v", err)
			}
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil || string(data) != original {
			t.Fatalf("restored log = %q, %v", data, err)
		}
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
