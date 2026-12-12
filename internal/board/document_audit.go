package board

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"strconv"
	"time"
	"unicode/utf8"
)

const auditPath = "audit.csv"
const auditBodyLimit = 1 << 20
const auditDiffCells = 1_000_000

var auditHeader = []string{
	"changed_at", "principal", "action", "id", "name", "format", "schemaId",
	"scope", "status", "previous_status", "changed_fields", "characters_changed",
}

func (d *Documents) recordAudit(action string, doc document, previousStatus, fields, count string) error {
	row := []string{
		time.Now().UTC().Format(time.RFC3339Nano), d.access.actor, action, doc.ID, doc.Name,
		doc.Format, doc.SchemaID, doc.Scope, doc.Status, previousStatus, fields, count,
	}
	if err := appendAudit(d.access.root, row, d.writeAuditRow); err != nil {
		return fmt.Errorf("document %s change was saved but its audit row could not be recorded: %w", doc.ID, err)
	}
	return nil
}

func (d *Documents) recordAuditUpdate(before, after document, current []byte, replacement *[]byte) error {
	fields := auditChangedFields(before, after)
	if replacement == nil && len(fields) == 0 {
		return nil
	}
	count := "0"
	if replacement != nil {
		count = auditDiffCount(current, *replacement)
	}
	previousStatus := ""
	if before.Status != after.Status {
		previousStatus = before.Status
	}
	encodedFields, err := json.Marshal(fields)
	if err != nil {
		return fmt.Errorf("document %s change was saved but its audit row could not be recorded: %w", after.ID, err)
	}
	return d.recordAudit("update", after, previousStatus, string(encodedFields), count)
}

func appendAudit(root *os.Root, row []string, writeRow func(auditAppendFile, []byte) error) error {
	var data bytes.Buffer
	writer := csv.NewWriter(&data)
	file, err := openRegular(root, auditPath, os.O_RDWR)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return err
	}
	if missing {
		if err := writer.Write(auditHeader); err != nil {
			return err
		}
	}
	writeErr := writer.Write(row)
	writer.Flush()
	writeErr = errors.Join(writeErr, writer.Error())
	if missing {
		if writeErr != nil {
			return writeErr
		}
		return createFile(root, auditPath, data.Bytes())
	}
	if writeErr == nil {
		writeErr = writeRow(file, data.Bytes())
	}
	return errors.Join(writeErr, file.Close())
}

type auditAppendFile interface {
	Seek(int64, int) (int64, error)
	io.ReaderAt
	Write([]byte) (int, error)
	Truncate(int64) error
}

func appendAuditRow(file auditAppendFile, row []byte) error {
	length, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	if length == 0 {
		return errors.New("audit CSV is missing its header")
	}
	var end [1]byte
	if _, err := file.ReadAt(end[:], length-1); err != nil {
		return err
	}
	if end[0] != '\n' {
		// CSV allows a final record without a line terminator. Validate before
		// adding one so a torn append cannot be mistaken for a complete row.
		data, err := io.ReadAll(io.NewSectionReader(file, 0, length))
		if err != nil {
			return err
		}
		if _, err := parseAuditLog(data); err != nil {
			return fmt.Errorf("invalid audit CSV without a final line terminator: %w", err)
		}
		row = append([]byte{'\n'}, row...)
	}
	n, err := file.Write(row)
	if err == nil && n == len(row) {
		return nil
	}
	if err == nil {
		err = io.ErrShortWrite
	}
	if n > 0 {
		if restoreErr := file.Truncate(length); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("could not restore audit CSV to %d bytes: %w", length, restoreErr))
		}
	}
	return err
}

var auditPublicFields = []string{
	"assignee", "concept", "description", "format", "id", "milestone",
	"name", "reviewComments", "schemaId", "scope", "status",
}

func auditChangedFields(before, after document) []string {
	fields := make([]string, 0)
	for i, changed := range [...]bool{
		before.Assignee != after.Assignee,
		before.Concept != after.Concept,
		before.Description != after.Description,
		before.Format != after.Format,
		before.ID != after.ID,
		before.Milestone != after.Milestone,
		before.Name != after.Name,
		!maps.Equal(before.Reviews, after.Reviews),
		before.SchemaID != after.SchemaID,
		before.Scope != after.Scope,
		before.Status != after.Status,
	} {
		if changed {
			fields = append(fields, auditPublicFields[i])
		}
	}
	return fields
}

func auditBodyCount(body []byte) string {
	if len(body) > auditBodyLimit || !utf8.Valid(body) {
		return ""
	}
	return strconv.Itoa(utf8.RuneCount(body))
}

func auditDeletedBodyCount(scope *os.Root, name string) string {
	file, err := openRegular(scope, name, os.O_RDONLY)
	if err != nil {
		return ""
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, auditBodyLimit+1))
	if err != nil {
		return ""
	}
	return auditBodyCount(body)
}

func auditDiffCount(before, after []byte) string {
	if len(before) > auditBodyLimit || len(after) > auditBodyLimit || !utf8.Valid(before) || !utf8.Valid(after) {
		return ""
	}
	a, b := []rune(string(before)), []rune(string(after))
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	if len(a) < len(b) {
		a, b = b, a
	}
	if len(b) == 0 {
		return strconv.Itoa(len(a))
	}
	if len(a) > auditDiffCells/len(b) {
		return ""
	}
	// The longest common subsequence is the part left unchanged by a shortest
	// insertion-and-deletion diff. Keep only one row of the DP matrix.
	common := make([]int, len(b)+1)
	for _, left := range a {
		diagonal := 0
		for j, right := range b {
			above := common[j+1]
			if left == right {
				common[j+1] = diagonal + 1
			} else {
				common[j+1] = max(above, common[j])
			}
			diagonal = above
		}
	}
	return strconv.Itoa(len(a) + len(b) - 2*common[len(b)])
}
