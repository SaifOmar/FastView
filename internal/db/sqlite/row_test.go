package sqlite

import (
	"context"
	"testing"
)

func TestFetchRowRoundTrip(t *testing.T) {
	c := openWriteDB(t)
	ctx := context.Background()
	if err := c.UpdateCell(ctx, "items", "id", []byte("2"), "name", []byte("edited")); err != nil {
		t.Fatalf("UpdateCell: %v", err)
	}
	cols, row, err := c.FetchRow(ctx, "items", "id", []byte("2"))
	if err != nil {
		t.Fatalf("FetchRow: %v", err)
	}
	if len(cols) != 4 || len(row) != 4 {
		t.Fatalf("FetchRow returned %d columns and %d cells, want 4 and 4", len(cols), len(row))
	}
	if row[0] == nil || string(row[0]) != "2" {
		t.Errorf("id = %v, want 2", row[0])
	}
	if row[1] == nil || string(row[1]) != "edited" {
		t.Errorf("name = %v, want edited", row[1])
	}
	if row[2] != nil {
		t.Errorf("note = %v, want SQL NULL", row[2])
	}
	if _, _, err := c.FetchRow(ctx, "items", "id", []byte("999")); err == nil {
		t.Error("fetching a missing primary key should fail")
	}
	if _, _, err := c.FetchRow(ctx, "items", "name", []byte("edited")); err == nil {
		t.Error("fetching by a non-key column should fail")
	}
}
