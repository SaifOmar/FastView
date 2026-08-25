package sqlite

import (
	"fmt"
	"strings"

	"fastview/internal/db"
)

// filterKeywords are the non-identifier SQL words a WHERE fragment may
// contain. Anything word-like outside this set and outside the table's
// columns is rejected — that is the injection boundary (plans D6).
var filterKeywords = map[string]bool{
	"AND": true, "OR": true, "NOT": true, "LIKE": true, "GLOB": true,
	"IN": true, "IS": true, "NULL": true, "BETWEEN": true,
	"CASE": true, "WHEN": true, "THEN": true, "ELSE": true, "END": true,
	"TRUE": true, "FALSE": true, "ESCAPE": true, "COLLATE": true,
}

// filterOps are the operator/punctuation runes allowed between tokens.
func filterOp(tok string) bool {
	for _, r := range []string{"(", ")", ",", "=", "!=", "<>", "<", ">", "<=", ">=", "+", "-", "*", "/", "%"} {
		if tok == r {
			return true
		}
	}
	return false
}

// ValidateFilter enforces the D6 filter contract: fragment is a raw
// WHERE expression, but every identifier it references must be a known
// column of the target table, statement-level escapes (semicolon,
// comments) are rejected outright, and string/quoted literals are
// skipped. Empty fragment means no filter.
func ValidateFilter(fragment string, cols []db.Column) error {
	fragment = strings.TrimSpace(fragment)
	if fragment == "" {
		return nil
	}
	known := make(map[string]bool, len(cols))
	for _, c := range cols {
		known[strings.ToLower(c.Name)] = true
	}

	for _, tok := range tokenizeFilter(fragment) {
		switch {
		case tok.kind == tokString:
			// literal, fine
		case filterOp(tok.text):
			// operator, fine
		case isNumber(tok.text):
			// numeric literal, fine
		case strings.EqualFold(tok.text, "AND") || filterKeywords[strings.ToUpper(tok.text)]:
			// keyword, fine
		case known[strings.ToLower(tok.text)]:
			// column reference, fine
		default:
			return fmt.Errorf("filter: unknown identifier %q (must be a column of this table)", tok.text)
		}
	}
	return nil
}

type tokKind uint8

const (
	tokWord tokKind = iota
	tokString
)

type filterTok struct {
	text string
	kind tokKind
}

// tokenizeFilter splits on whitespace and punctuation except inside
// single- or double-quoted literals (doubled quote escapes).
// Semicolons and comment starters abort immediately.
func tokenizeFilter(f string) []filterTok {
	var toks []filterTok
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			toks = append(toks, filterTok{cur.String(), tokWord})
			cur.Reset()
		}
	}
	runes := []rune(f)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\'' || r == '"':
			flush()
			q := r
			j := i + 1
			for ; j < len(runes); j++ {
				if runes[j] == q {
					if j+1 < len(runes) && runes[j+1] == q { // doubled = escape
						j++
						continue
					}
					break
				}
			}
			toks = append(toks, filterTok{string(runes[i : j+1]), tokString})
			i = j
		case r == ';':
			flush()
			toks = append(toks, filterTok{";", tokWord})
		case r == '-' && i+1 < len(runes) && runes[i+1] == '-':
			flush()
			toks = append(toks, filterTok{"--", tokWord})
		case r == '/' && i+1 < len(runes) && runes[i+1] == '*':
			flush()
			toks = append(toks, filterTok{"/*", tokWord})
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			flush()
		case r == '.' && i > 0 && i+1 < len(runes) &&
			isDigit(runes[i-1]) && isDigit(runes[i+1]):
			// decimal point inside a numeric literal
			cur.WriteRune(r)
		case isWordRune(r):
			cur.WriteRune(r)
		default:
			flush()
			toks = append(toks, filterTok{string(r), tokWord})
		}
	}
	flush()
	return toks
}

func isWordRune(r rune) bool {
	return r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r > 127
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

func isNumber(s string) bool {
	if s == "" {
		return false
	}
	dot := false
	for i, r := range s {
		switch {
		case isDigit(r):
		case r == '.' && !dot && len(s) > 1:
			dot = true
		case (r == '-' || r == '+') && i == 0:
		default:
			return false
		}
	}
	return true
}

// buildPageSQL assembles the paged SELECT for SQLite. SortCol must be a
// catalog-known column (whitelist); table and sort identifiers go
// through QuoteIdent; limit/offset stay parameterized.
func buildPageSQL(table string, q db.PageQuery, cols []db.Column) (string, error) {
	if q.Limit <= 0 {
		return "", fmt.Errorf("page: limit must be > 0, got %d", q.Limit)
	}
	if q.Offset < 0 {
		return "", fmt.Errorf("page: offset must be >= 0, got %d", q.Offset)
	}

	colNames := make(map[string]bool, len(cols))
	for _, c := range cols {
		colNames[strings.ToLower(c.Name)] = true
	}
	if !colNames[strings.ToLower(q.SortCol)] {
		return "", fmt.Errorf("page: sort column %q is not a catalog column of %q", q.SortCol, table)
	}

	sqlStr := "SELECT * FROM " + QuoteIdent(table)
	if err := ValidateFilter(q.Filter, cols); err != nil {
		return "", fmt.Errorf("page: %w", err)
	}
	if strings.TrimSpace(q.Filter) != "" {
		sqlStr += " WHERE " + q.Filter
	}

	dir := "ASC"
	if q.SortDir == db.SortDesc {
		dir = "DESC"
	}
	sqlStr += " ORDER BY " + QuoteIdent(q.SortCol) + " " + dir
	sqlStr += " LIMIT ? OFFSET ?"
	return sqlStr, nil
}
