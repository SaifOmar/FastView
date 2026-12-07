// Shared filter validation used by every adapter (plans D6): a raw
// WHERE fragment is allowed as a power-user escape hatch, but every
// identifier it references must be a column of the target table and
// statement-level escapes are rejected. This lives beside the frozen
// contract file; adding it is not a contract change.
package db

import (
	"fmt"
	"strings"
)

// FilterKeywords are the non-identifier SQL words a WHERE fragment may contain.
var FilterKeywords = map[string]bool{
	"AND": true, "OR": true, "NOT": true, "LIKE": true, "GLOB": true,
	"IN": true, "IS": true, "NULL": true, "BETWEEN": true,
	"CASE": true, "WHEN": true, "THEN": true, "ELSE": true, "END": true,
	"TRUE": true, "FALSE": true, "ESCAPE": true, "COLLATE": true,
}

// FilterOp reports whether tok is an allowed operator/punctuation token.
func FilterOp(tok string) bool {
	switch tok {
	case "(", ")", ",", "=", "!=", "<>", "<", ">", "<=", ">=", "+", "-", "*", "/", "%":
		return true
	}
	return false
}

// ValidateFilterFor adapts db.ValidateFilter to the State.SetFilter callback
// signature (table is unused for sqlite — columns are the whitelist).
func ValidateFilterFor(table string, cols []Column, fragment string) error {
	return ValidateFilter(fragment, cols)
}

// ValidateFilter enforces the D6 filter contract. Empty fragment means
// no filter. See package comment for the policy.
func ValidateFilter(fragment string, cols []Column) error {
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
		case FilterOp(tok.text):
			// operator, fine
		case IsNumber(tok.text):
			// numeric literal, fine
		case FilterKeywords[strings.ToUpper(tok.text)]:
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
// Semicolons and comment starters become ordinary words so ValidateFilter
// rejects them (they are never legitimate inside a WHERE expression).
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
		case r == '`':
			flush()
			j := i + 1
			var ident strings.Builder
			for ; j < len(runes); j++ {
				if runes[j] == '`' {
					if j+1 < len(runes) && runes[j+1] == '`' {
						ident.WriteRune('`')
						j++
						continue
					}
					break
				}
				ident.WriteRune(runes[j])
			}
			toks = append(toks, filterTok{ident.String(), tokWord})
			i = j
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
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			flush()
		case r == ';' || (r == '-' && i+1 < len(runes) && runes[i+1] == '-') ||
			(r == '/' && i+1 < len(runes) && runes[i+1] == '*'):
			// statement terminator / comment starters: emitted as their
			// own words so ValidateFilter rejects them outright
			flush()
			if r == '-' {
				toks = append(toks, filterTok{"--", tokWord})
				i++
			} else if r == '/' {
				toks = append(toks, filterTok{"/*", tokWord})
				i++
			} else {
				toks = append(toks, filterTok{";", tokWord})
			}
		case r == '.' && i > 0 && i+1 < len(runes) &&
			IsDigit(runes[i-1]) && IsDigit(runes[i+1]):
			// decimal point inside a numeric literal
			cur.WriteRune(r)
		case IsWordRune(r):
			cur.WriteRune(r)
		default:
			flush()
			toks = append(toks, filterTok{string(r), tokWord})
		}
	}
	flush()
	return toks
}

// IsDigit reports whether r is an ASCII digit.
func IsDigit(r rune) bool { return r >= '0' && r <= '9' }

// IsWordRune reports whether r can appear inside a bare SQL word.
func IsWordRune(r rune) bool {
	return r == '_' || IsDigit(r) || (r >= 'a' && r <= 'z') ||
		(r >= 'A' && r <= 'Z') || r > 127
}

// IsNumber reports whether s parses as a plain numeric literal token.
func IsNumber(s string) bool {
	if s == "" {
		return false
	}
	dot := false
	for i, r := range s {
		switch {
		case IsDigit(r):
		case r == '.' && !dot && len(s) > 1:
			dot = true
		case (r == '-' || r == '+') && i == 0:
		default:
			return false
		}
	}
	return true
}
