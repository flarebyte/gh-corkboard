package board

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/flarebyte/gh-corkboard/internal/testrepo"
)

func TestDocumentPreviewUsesReadPermissionAndBoundedUTF8(t *testing.T) {
	dir := testrepo.New(t)
	const actor = "human:owner"
	if _, err := Init(dir, actor); err != nil {
		t.Fatal(err)
	}
	if err := WithAccess(dir, actor, true, func(a *Access) error { return a.CreateTopic("testing") }); err != nil {
		t.Fatal(err)
	}
	var doc DocumentMetadata
	content := []byte(strings.Repeat("é", 20))
	if err := WithDocuments(dir, actor, true, func(d *Documents) error {
		var err error
		doc, err = d.Create(CreateOptions{Scope: "topic:testing", Name: "preview", Format: "md"}, content)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := WithAccess(dir, actor, true, func(a *Access) error { return a.AddPrincipal("human:viewer", "member") }); err != nil {
		t.Fatal(err)
	}
	var preview DocumentPreview
	if err := WithDocuments(dir, actor, false, func(d *Documents) error {
		var err error
		preview, err = d.Preview(doc.ID, 9)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := WithAccess(dir, actor, true, func(a *Access) error {
		_, err := a.ChangeGrant("topic:testing", "human:viewer", "read", true)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := WithDocuments(dir, "human:viewer", false, func(d *Documents) error { _, err := d.Preview(doc.ID, 16); return err }); err == nil || !strings.Contains(err.Error(), "board administrator") {
		t.Fatalf("non-admin preview error = %v", err)
	}
	if !preview.Truncated || preview.Metadata.ID != doc.ID || !strings.HasPrefix(string(preview.Content), "é") || !isValidUTF8(preview.Content) || len(preview.Content) > 8 {
		t.Fatalf("preview = %+v", preview)
	}
	if err := WithDocuments(dir, actor, false, func(d *Documents) error { _, err := d.Preview("00000000-0000-4000-8000-000000000000", 10); return err }); !errors.Is(err, documentUnavailable) {
		t.Fatalf("missing preview error = %v", err)
	}
}

func isValidUTF8(data []byte) bool { return utf8.Valid(data) }
