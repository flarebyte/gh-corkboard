package docformat

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// ParseCSVPreview returns at most maxRecords complete records, counting the
// header. When hasMore is true, an unterminated final record is omitted.
func ParseCSVPreview(input []byte, maxRecords int, hasMore bool) (CSV, bool, error) {
	if maxRecords < 1 {
		maxRecords = 1
	}
	if !utf8.Valid(input) {
		return CSV{}, false, errors.New("content is not valid UTF-8")
	}
	complete := make([]int, 0, maxRecords)
	start, records, quoted, cellStart := 0, 0, false, true
	for i := 0; i < len(input); i++ {
		switch input[i] {
		case '"':
			if quoted && i+1 < len(input) && input[i+1] == '"' {
				i++
			} else if quoted {
				quoted = false
			} else if cellStart {
				quoted = true
				cellStart = false
			}
		case ',':
			if !quoted {
				cellStart = true
			}
		case '\n':
			if !quoted {
				end := i
				if end > start && input[end-1] == '\r' {
					end--
				}
				complete = append(complete, end)
				records++
				start, cellStart = i+1, true
				if records == maxRecords {
					if i+1 < len(input) || hasMore {
						return parsePreviewPrefix(input, complete, start, true)
					}
					return parsePreviewPrefix(input, complete, start, false)
				}
			}
		default:
			if !quoted {
				cellStart = false
			}
		}
	}
	if !hasMore && !quoted && start < len(input) {
		complete = append(complete, len(input))
	} else if !hasMore && quoted {
		_, err := ParseCSV(string(input))
		return CSV{}, false, err
	}
	return parsePreviewPrefix(input, complete, start, hasMore || quoted)
}

func parsePreviewPrefix(input []byte, ends []int, start int, truncated bool) (CSV, bool, error) {
	if len(ends) == 0 {
		if truncated {
			return CSV{}, true, nil
		}
		return CSV{}, false, errors.New("CSV requires a header")
	}
	end := ends[len(ends)-1]
	if end < start && start <= len(input) {
		end = start
	}
	content := string(input[:end])
	if end < len(input) && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	table, err := ParseCSV(content)
	if err != nil {
		return CSV{}, false, err
	}
	return table, truncated, nil
}
