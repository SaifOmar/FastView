package core

import (
	"errors"
	"strings"
)

// GuardQuery rejects anything that is not a single read-only statement.
//
// Both backends already refuse writes at the engine level behind this — SQLite
// on a mode=ro handle with query_only set, Postgres inside a read-only
// transaction — so the guard is not what stops a stray DELETE. It is what stops
// a user pasting three statements and silently running the first two while the
// third errored, and what turns that into a sentence rather than a stack trace.
func GuardQuery(stmt string) error {
	body, err := stripLeadingNoise(stmt)
	if err != nil {
		return err
	}
	if body == "" {
		return errors.New("type a query first")
	}
	if _, ok := trailingStatement(body); ok {
		return errors.New("one statement at a time: the console runs a single query")
	}
	word := firstWord(body)
	switch strings.ToUpper(word) {
	case "SELECT", "WITH", "VALUES", "EXPLAIN":
		return nil
	}
	return errors.New("only SELECT, WITH, VALUES and EXPLAIN run here — this is a viewer")
}

// stripLeadingNoise removes whitespace and comments from the front of a
// statement, so a query that opens with an explanatory comment is not refused
// for the wrong reason.
func stripLeadingNoise(stmt string) (string, error) {
	s := stmt
	for {
		s = strings.TrimSpace(s)
		switch {
		case strings.HasPrefix(s, "--"):
			i := strings.IndexByte(s, '\n')
			if i < 0 {
				return "", nil
			}
			s = s[i+1:]
		case strings.HasPrefix(s, "/*"):
			i := strings.Index(s[2:], "*/")
			if i < 0 {
				// An unterminated comment is a typo, not a query.
				return "", errors.New("unterminated comment")
			}
			s = s[i+4:]
		default:
			return s, nil
		}
	}
}

// trailingStatement reports whether anything follows a statement-terminating
// semicolon, ignoring the semicolons people leave lying around at the end.
// Quoted text and comments are skipped: a ';' inside a string literal is data.
func trailingStatement(s string) (string, bool) {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'', '"':
			i = skipQuoted(s, i)
		case '-':
			if i+1 < len(s) && s[i+1] == '-' {
				j := strings.IndexByte(s[i:], '\n')
				if j < 0 {
					return "", false
				}
				i += j
			}
		case '/':
			if i+1 < len(s) && s[i+1] == '*' {
				j := strings.Index(s[i+2:], "*/")
				if j < 0 {
					return "", false
				}
				i += j + 3
			}
		case ';':
			if strings.TrimSpace(s[i+1:]) != "" {
				return strings.TrimSpace(s[i+1:]), true
			}
			return "", false
		}
	}
	return "", false
}

// skipQuoted returns the index of the closing quote for the one starting at i,
// doubling inside the literal as an escape (SQL's ” rule).
func skipQuoted(s string, i int) int {
	q := s[i]
	for j := i + 1; j < len(s); j++ {
		switch s[j] {
		case q:
			if j+1 < len(s) && s[j+1] == q {
				j++ // '' inside the literal
				continue
			}
			return j
		}
	}
	return len(s)
}

// firstWord is the leading identifier of a statement.
func firstWord(s string) string {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '(':
			return s[:i]
		}
	}
	return s
}
