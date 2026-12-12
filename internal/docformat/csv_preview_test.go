package docformat

import (
	"strings"
	"testing"
)

func TestParseCSVPreviewKeepsCompleteRowsAtCutoff(t *testing.T) {
	input := []byte("name,value\nalpha,1\n\"multi\nline\",2\npartial,\"unfinished")
	table, truncated, err := ParseCSVPreview(input, 10, true)
	if err != nil || !truncated || len(table.Rows) != 2 || table.Rows[1][0] != "multi\nline" {
		t.Fatalf("preview = %+v, truncated=%v, err=%v", table, truncated, err)
	}
}

func TestParseCSVPreviewBoundsRowsAndAcceptsExactEOF(t *testing.T) {
	exact := []byte("id,name\n1,one\n2,two\n")
	table, truncated, err := ParseCSVPreview(exact, 3, false)
	if err != nil || truncated || len(table.Rows) != 2 {
		t.Fatalf("exact preview = %+v, truncated=%v, err=%v", table, truncated, err)
	}
	table, truncated, err = ParseCSVPreview(exact, 3, true)
	if err != nil || !truncated || len(table.Rows) != 2 {
		t.Fatalf("bounded preview = %+v, truncated=%v, err=%v", table, truncated, err)
	}
}

func TestParseCSVPreviewOversizedHeaderAndMalformedCompleteRow(t *testing.T) {
	header := strings.Repeat("h", 64)
	table, truncated, err := ParseCSVPreview([]byte(header), 10, true)
	if err != nil || !truncated || table.Columns != nil {
		t.Fatalf("oversized header = %+v, truncated=%v, err=%v", table, truncated, err)
	}
	if _, _, err := ParseCSVPreview([]byte("a,b\n1,\"bad\"tail\n"), 10, false); err == nil {
		t.Fatal("malformed complete record was accepted")
	}
	if _, _, err := ParseCSVPreview(nil, 10, false); err == nil {
		t.Fatal("empty CSV was accepted")
	}
}
