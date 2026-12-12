package board

import (
	"bytes"
	"cmp"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flarebyte/gh-corkboard/internal/docformat"
)

type AuditEntry struct {
	Timestamp    time.Time
	FractionTail string // Significant fractional digits beyond time.Time precision.
	Cells        []string
}

// CompareAuditTimestamps orders entries newest first, including fractional
// digits beyond Go's nanosecond timestamp precision.
func CompareAuditTimestamps(a, b AuditEntry) int {
	return cmp.Or(b.Timestamp.Compare(a.Timestamp), cmp.Compare(b.FractionTail, a.FractionTail))
}

type AuditLog struct {
	CSV     []byte
	Header  []string
	Entries []AuditEntry
}

// ReadAuditLog uses board-file access, including for historical principals and scopes.
func ReadAuditLog(dir string) (AuditLog, error) {
	var data []byte
	err := withLockedBoard(dir, false, func(root, _ *os.Root) error {
		file, err := openRegular(root, auditPath, os.O_RDONLY)
		if errors.Is(err, os.ErrNotExist) {
			data = []byte(strings.Join(auditHeader, ",") + "\n")
			return nil
		}
		if err != nil {
			return fmt.Errorf("open %s: %w", auditPath, err)
		}
		data, err = io.ReadAll(file)
		if err := errors.Join(err, file.Close()); err != nil {
			return fmt.Errorf("read %s: %w", auditPath, err)
		}
		return nil
	})
	if err != nil {
		return AuditLog{}, err
	}
	log, err := parseAuditLog(data)
	if err != nil {
		return AuditLog{}, fmt.Errorf("%s: %w", auditPath, err)
	}
	return log, nil
}

func parseAuditLog(data []byte) (AuditLog, error) {
	if !utf8.Valid(data) {
		return AuditLog{}, errors.New("invalid UTF-8")
	}
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = len(auditHeader)
	header, err := reader.Read()
	if err != nil || !slices.Equal(header, auditHeader) || startsWithBlankCSVLine(data) {
		return AuditLog{}, errors.New("unexpected CSV header")
	}
	log := AuditLog{CSV: data, Header: header}
	for row := 2; ; row++ {
		remaining := data[reader.InputOffset():]
		if startsWithBlankCSVLine(remaining) {
			return AuditLog{}, fmt.Errorf("row %d: blank CSV row", row)
		}
		cells, err := reader.Read()
		if errors.Is(err, io.EOF) {
			return log, nil
		}
		if err != nil {
			return AuditLog{}, fmt.Errorf("row %d: %w", row, err)
		}
		entry, err := parseAuditEntry(cells)
		if err != nil {
			return AuditLog{}, fmt.Errorf("row %d: %w", row, err)
		}
		log.Entries = append(log.Entries, entry)
	}
}

func startsWithBlankCSVLine(data []byte) bool {
	return bytes.HasPrefix(data, []byte("\n")) || bytes.HasPrefix(data, []byte("\r\n"))
}

// time.Parse also accepts single-digit hours and comma fractions.
var auditTimestamp = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]+)?(Z|[+-]00:00)$`)

func parseAuditEntry(cells []string) (AuditEntry, error) {
	at, err := time.Parse(time.RFC3339Nano, cells[0])
	if err != nil || !auditTimestamp.MatchString(cells[0]) {
		return AuditEntry{}, errors.New("changed_at must be an RFC 3339 UTC timestamp")
	}
	_, _, principalValid := principalParts(cells[1])
	if !principalValid || !uuidV4.MatchString(cells[3]) || !validSlug(cells[4]) ||
		!docformat.Valid(cells[5]) || (cells[6] != "" && !validSlug(cells[6])) ||
		!validScope(cells[7]) || !slices.Contains(statuses, cells[8]) {
		return AuditEntry{}, errors.New("invalid principal or catalog metadata")
	}
	if cells[11] != "" {
		if _, err := strconv.ParseUint(cells[11], 10, 64); err != nil {
			return AuditEntry{}, errors.New("characters_changed must be blank or a nonnegative integer")
		}
	}
	switch cells[2] {
	case "create", "delete":
		if cells[9] != "" || cells[10] != "" {
			return AuditEntry{}, errors.New("create and delete require empty update fields")
		}
	case "update":
		var fields []string
		if err := json.Unmarshal([]byte(cells[10]), &fields); err != nil || fields == nil {
			return AuditEntry{}, errors.New("changed_fields must be an array of public metadata field names")
		}
		for i, field := range fields {
			if !slices.Contains(auditPublicFields, field) || (i > 0 && field <= fields[i-1]) {
				return AuditEntry{}, errors.New("changed_fields must contain unique public metadata field names in alphabetical order")
			}
		}
		previous := cells[9]
		if (previous != "") != slices.Contains(fields, "status") ||
			(previous != "" && (!slices.Contains(statuses, previous) || previous == cells[8])) {
			return AuditEntry{}, errors.New("previous_status must describe the recorded status transition")
		}
		cells = slices.Clone(cells)
		cells[10] = strings.Join(fields, ", ")
	default:
		return AuditEntry{}, errors.New("action must be create, update, or delete")
	}
	entry := AuditEntry{Timestamp: at, Cells: cells}
	if _, fraction, ok := strings.Cut(cells[0], "."); ok {
		if end := strings.IndexAny(fraction, "Z+-"); end > 9 {
			entry.FractionTail = strings.TrimRight(fraction[9:end], "0")
		}
	}
	return entry, nil
}
