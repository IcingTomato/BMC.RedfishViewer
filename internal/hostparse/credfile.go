package hostparse

import (
	"fmt"
	"os"
	"strings"
)

// CredentialRecord stores per-host credentials loaded from a credential file.
type CredentialRecord struct {
	Host       string
	UserName   string
	Password   string
	LineNumber int
}

var headerKeywords = map[string]struct{}{
	"ip":       {},
	"host":     {},
	"hostname": {},
	"address":  {},
	"地址":       {},
}

// ReadCredentials reads a UTF-8 credential file (CSV, Tab, or whitespace separated)
// returning a map keyed by canonical host (IP literal or lowercase hostname).
func ReadCredentials(path string) (map[string]CredentialRecord, []string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("read credential file: %w", err)
	}
	text := strings.TrimPrefix(string(raw), "\uFEFF")
	lines := strings.Split(text, "\n")
	records := make(map[string]CredentialRecord)
	var order []string
	for idx, rawLine := range lines {
		rawLine = strings.TrimRight(rawLine, "\r")
		line := strings.TrimSpace(rawLine)
		lineNo := idx + 1
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var fields []string
		switch {
		case strings.Contains(line, ","):
			fields, err = parseCSVLine(line)
			if err != nil {
				return nil, nil, fmt.Errorf("line %d: %w", lineNo, err)
			}
		case strings.Contains(rawLine, "\t"):
			fields = strings.Split(rawLine, "\t")
		default:
			fields = splitWhitespace(line)
		}
		if len(fields) > 3 {
			return nil, nil, fmt.Errorf("line %d of the credential file has more than 3 columns", lineNo)
		}
		padded := [3]string{}
		for i := 0; i < len(fields) && i < 3; i++ {
			padded[i] = strings.TrimSpace(fields[i])
		}
		hostToken := padded[0]
		if _, isHeader := headerKeywords[strings.ToLower(hostToken)]; isHeader {
			continue
		}
		key := CanonicalHost(hostToken)
		if err := ValidateSingleHost(key); err != nil {
			return nil, nil, fmt.Errorf("invalid host on line %d of the credential file: %s", lineNo, hostToken)
		}
		rec := CredentialRecord{
			Host:       key,
			UserName:   padded[1],
			Password:   padded[2],
			LineNumber: lineNo,
		}
		if prev, exists := records[key]; exists {
			if prev.UserName != rec.UserName || prev.Password != rec.Password {
				return nil, nil, fmt.Errorf("conflicting credentials for %s on lines %d and %d of the credential file", key, lineNo, prev.LineNumber)
			}
			continue
		}
		records[key] = rec
		order = append(order, key)
	}
	if len(records) == 0 {
		return nil, nil, fmt.Errorf("the credential file contains no valid records")
	}
	return records, order, nil
}

func splitWhitespace(line string) []string {
	first := strings.IndexAny(line, " \t")
	if first < 0 {
		return []string{line}
	}
	secondStart := first
	for secondStart < len(line) && (line[secondStart] == ' ' || line[secondStart] == '\t') {
		secondStart++
	}
	rest := line[secondStart:]
	if rest == "" {
		return []string{line[:first]}
	}
	second := strings.IndexAny(rest, " \t")
	if second < 0 {
		return []string{line[:first], rest}
	}
	thirdStart := second
	for thirdStart < len(rest) && (rest[thirdStart] == ' ' || rest[thirdStart] == '\t') {
		thirdStart++
	}
	if thirdStart >= len(rest) {
		return []string{line[:first], rest[:second]}
	}
	return []string{line[:first], rest[:second], rest[thirdStart:]}
}

func parseCSVLine(line string) ([]string, error) {
	var fields []string
	var buf strings.Builder
	quoted := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if ch == '"' {
			if quoted && i+1 < len(line) && line[i+1] == '"' {
				buf.WriteByte('"')
				i++
			} else {
				quoted = !quoted
			}
		} else if ch == ',' && !quoted {
			fields = append(fields, buf.String())
			buf.Reset()
		} else {
			buf.WriteByte(ch)
		}
	}
	if quoted {
		return nil, fmt.Errorf("the credential file contains an unclosed CSV quote")
	}
	fields = append(fields, buf.String())
	return fields, nil
}
