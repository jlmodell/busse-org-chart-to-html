package main

import "testing"

func TestParseRef(t *testing.T) {
	cases := map[string][2]int{"A1": {0, 0}, "AX2": {49, 1}, "$B$15": {1, 14}}
	for in, want := range cases {
		c, r, ok := parseRef(in)
		if !ok || c != want[0] || r != want[1] {
			t.Errorf("parseRef(%q) = %d,%d,%v want %v", in, c, r, ok, want)
		}
	}
}

func TestCodeRE(t *testing.T) {
	if m := codeRE.FindStringSubmatch("Director of Regulatory Affairs\n(QA16) "); m == nil || m[1] != "QA16" {
		t.Errorf("code not found: %v", m)
	}
	if codeRE.MatchString("Pharmacy Establishment Technician\n(LAB)") {
		t.Error("(LAB) should not count as a job code")
	}
	if !posRE.MatchString("Pharmacy Establishment Technician\n(LAB)") {
		t.Error("(LAB) should still be a position")
	}
}

func TestColPx(t *testing.T) {
	if got := colPx(9.140625); got != 64 {
		t.Errorf("colPx(9.140625) = %v, want 64", got)
	}
}
