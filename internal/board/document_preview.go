package board

import (
	"errors"
	"io"
	"os"
	"unicode/utf8"
)

const DocumentPreviewLimit = 32 << 10

type DocumentPreview struct {
	Metadata  DocumentMetadata
	Content   []byte
	Truncated bool
}

// Preview reads a bounded UTF-8 prefix for an administrator using the same
// read permission and root-confined file access as Get. The caller must keep
// this operation under the normal shared board lock.
func (d *Documents) Preview(id string, limit int) (DocumentPreview, error) {
	if d.access.policy.role(d.access.actor) != "admin" {
		return DocumentPreview{}, errors.New("operation requires a board administrator")
	}
	if limit <= 0 || limit > DocumentPreviewLimit {
		limit = DocumentPreviewLimit
	}
	doc, _, err := d.selectDocument(id, "read")
	if err != nil {
		return DocumentPreview{}, err
	}
	file, err := d.openDocument(doc)
	if errors.Is(err, os.ErrNotExist) {
		return DocumentPreview{}, documentUnavailable
	}
	if err != nil {
		return DocumentPreview{}, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, int64(limit+1)))
	if err != nil {
		return DocumentPreview{}, err
	}
	truncated := len(data) > limit
	if truncated {
		data = data[:limit]
		if !utf8.Valid(data) {
			trimmed := false
			for suffix := 1; suffix <= 3 && suffix <= len(data); suffix++ {
				if utf8.Valid(data[:len(data)-suffix]) && !utf8.FullRune(data[len(data)-suffix:]) {
					data, trimmed = data[:len(data)-suffix], true
					break
				}
			}
			if !trimmed {
				return DocumentPreview{}, errors.New("stored document is not valid UTF-8")
			}
		}
	}
	if !utf8.Valid(data) {
		return DocumentPreview{}, errors.New("stored document is not valid UTF-8")
	}
	return DocumentPreview{Metadata: doc.visibleMetadata(d.canReadLocator), Content: data, Truncated: truncated}, nil
}
