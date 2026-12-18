package main

import "testing"

func TestToUTF8(t *testing.T) {
	if got := toUTF8([]byte("Cede\xf1o")); got != "Cedeño" {
		t.Errorf("got %q", got)
	}
	if got := toUTF8([]byte("\xef\xbb\xbfMu\xc3\xb1oz")); got != "Muñoz" {
		t.Errorf("got %q", got)
	}
}
