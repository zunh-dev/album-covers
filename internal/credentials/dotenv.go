package credentials

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// readEnvFile reads a .env-style file without mutating the process environment.
// A missing file yields an empty map and no error. Malformed lines report only
// their line number so secrets never leak into error messages.
func readEnvFile(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, &FileError{Path: path, Reason: err.Error()}
	}
	vars, err := parseDotEnv(string(data))
	if err != nil {
		return nil, &FileError{Path: path, Reason: err.Error()}
	}
	return vars, nil
}

func parseDotEnv(content string) (map[string]string, error) {
	content = strings.TrimPrefix(content, "\uFEFF")
	content = strings.ReplaceAll(content, "\r\n", "\n")

	vars := make(map[string]string)
	lineNum := 0
	for line := range strings.SplitSeq(content, "\n") {
		lineNum++
		trimmed := trimLeftSpace(line)
		if trimmed == "" || trimmed[0] == '#' {
			continue
		}

		// Optional shell "export " prefix.
		if rest, ok := strings.CutPrefix(trimmed, "export"); ok && rest != "" && isSpace(rest[0]) {
			trimmed = trimLeftSpace(rest)
		}

		rawKey, rawVal, found := strings.Cut(trimmed, "=")
		if !found {
			return nil, fmt.Errorf("line %d is not in KEY=value form", lineNum)
		}
		key := trimRightSpace(rawKey)
		if !isValidEnvKey(key) {
			return nil, fmt.Errorf("line %d is not in KEY=value form", lineNum)
		}

		val, ok := parseEnvValue(rawVal)
		if !ok {
			return nil, fmt.Errorf("line %d is not in KEY=value form", lineNum)
		}
		vars[key] = val
	}
	return vars, nil
}

func parseEnvValue(raw string) (string, bool) {
	s := trimLeftSpace(raw)
	if s == "" {
		return "", true
	}
	switch s[0] {
	case '\'':
		end := strings.IndexByte(s[1:], '\'')
		if end < 0 {
			return "", false
		}
		val := s[1 : 1+end]
		rest := trimLeftSpace(s[2+end:])
		if rest != "" && rest[0] != '#' {
			return "", false
		}
		return val, true
	case '"':
		return parseDoubleQuoted(s[1:])
	default:
		// Strip inline comments preceded by whitespace.
		for i := range len(s) {
			if s[i] == '#' && (i == 0 || isSpace(s[i-1])) {
				s = s[:i]
				break
			}
		}
		return trimRightSpace(s), true
	}
}

func parseDoubleQuoted(s string) (string, bool) {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			rest := trimLeftSpace(s[i+1:])
			if rest != "" && rest[0] != '#' {
				return "", false
			}
			return out.String(), true
		case '\\':
			if i+1 >= len(s) {
				return "", false
			}
			i++
			switch s[i] {
			case 'n':
				out.WriteByte('\n')
			case 'r':
				out.WriteByte('\r')
			case 't':
				out.WriteByte('\t')
			case '"', '\\', '$':
				out.WriteByte(s[i])
			default:
				out.WriteByte('\\')
				out.WriteByte(s[i])
			}
		default:
			out.WriteByte(s[i])
		}
	}
	return "", false
}

func isValidEnvKey(key string) bool {
	if key == "" {
		return false
	}
	for i := range len(key) {
		c := key[i]
		isLetter := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLetter {
			return false
		}
		if !isLetter && !isDigit {
			return false
		}
	}
	return true
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t'
}

func trimLeftSpace(s string) string {
	return strings.TrimLeft(s, " \t")
}

func trimRightSpace(s string) string {
	return strings.TrimRight(s, " \t\r")
}
