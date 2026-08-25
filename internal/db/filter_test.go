// Shared filter validation tests — exercised through every adapter via
// its page builder, but the policy itself is unit-tested here.
package db

import "testing"

func TestValidateFilterAcceptsLegitimate(t *testing.T) {
	cols := []Column{{Name: "id"}, {Name: "name"}, {Name: "price"}}
	valid := []string{
		"",
		"   ",
		`price > 10`,
		`price BETWEEN 1 AND 100.5`,
		`name LIKE '%a''b%'`,
		`(price > 1 OR price < 0) AND name IS NOT NULL`,
		`id IN (1, 2, 3)`,
		`name GLOB '*x*'`,
		`name = '日本語 "quoted"' AND price <= 3`,
	}
	for _, f := range valid {
		if err := ValidateFilter(f, cols); err != nil {
			t.Errorf("ValidateFilter(%q) = %v, want nil", f, err)
		}
	}
}

func TestValidateFilterRejects(t *testing.T) {
	cols := []Column{{Name: "id"}, {Name: "name"}, {Name: "price"}}
	bad := []string{
		`1=1; DROP TABLE users`,   // statement terminator
		`id = 1 --`,               // line comment
		`id = 1 /*x*/ OR 1=1`,     // block comment
		`load_extension('x') = 1`, // function call
		`password = 'x'`,          // unknown column
		`secret_column IS NULL`,   // unknown column
	}
	for _, f := range bad {
		if err := ValidateFilter(f, cols); err == nil {
			t.Errorf("ValidateFilter(%q) accepted, want rejection", f)
		}
	}
}

func TestValidateFilterColumnCaseInsensitive(t *testing.T) {
	cols := []Column{{Name: "Price"}}
	if err := ValidateFilter(`price > 10`, cols); err != nil {
		t.Errorf("case-insensitive column ref rejected: %v", err)
	}
}

func TestIsNumber(t *testing.T) {
	yes := []string{"1", "-2", "+3", "1.5", ".5", "0.0"}
	no := []string{"", ".", "1.2.3", "abc", "1a"}
	for _, s := range yes {
		if !IsNumber(s) {
			t.Errorf("IsNumber(%q) = false, want true", s)
		}
	}
	for _, s := range no {
		if IsNumber(s) {
			t.Errorf("IsNumber(%q) = true, want false", s)
		}
	}
}
