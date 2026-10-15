package core

import "testing"

func TestGuardQueryAcceptsReads(t *testing.T) {
	stmts := []string{
		"SELECT 1",
		"select name from artists order by name",
		"  SELECT * FROM albums  ",
		"WITH t AS (SELECT 1) SELECT * FROM t",
		"VALUES (1), (2)",
		"EXPLAIN SELECT 1",
		"-- a note\nSELECT 1",
		"/* a note */ SELECT 1",
		"SELECT ';' FROM t",           // a semicolon inside a literal is data
		"SELECT 1 -- trailing note",   // so is one after a comment
		"SELECT 1;  ",                 // and a lone terminator is harmless
		`SELECT "weird;name" FROM t`,  // including inside a quoted identifier
		"SELECT 'it''s; fine' FROM t", // including an escaped quote before one
	}
	for _, s := range stmts {
		if err := GuardQuery(s); err != nil {
			t.Errorf("GuardQuery(%q) = %v, want nil", s, err)
		}
	}
}

func TestGuardQueryRejectsEverythingElse(t *testing.T) {
	tests := []struct {
		name string
		stmt string
	}{
		{"empty", ""},
		{"only a comment", "-- nothing here"},
		{"unterminated comment", "/* never closed SELECT 1"},
		{"insert", "INSERT INTO t VALUES (1)"},
		{"update", "UPDATE t SET a = 1"},
		{"delete", "DELETE FROM t"},
		{"drop", "DROP TABLE t"},
		{"pragma", "PRAGMA journal_mode = WAL"},
		{"attach", "ATTACH DATABASE 'x.db' AS x"},
		{"two statements", "SELECT 1; SELECT 2"},
		{"read then write", "SELECT 1; DELETE FROM t"},
		{"leading semicolon trick", "; DELETE FROM t"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := GuardQuery(tt.stmt); err == nil {
				t.Errorf("GuardQuery(%q) = nil, want a refusal", tt.stmt)
			}
		})
	}
}
