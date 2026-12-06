package main

import (
	"strings"
	"testing"
)

func TestRenderThisModule(t *testing.T) {
	page, err := render("../../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## cmd/nf-doctor", "## internal/explain", "## internal/preflight", "type Options", "func Run"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("missing %q", want)
		}
	}
}
