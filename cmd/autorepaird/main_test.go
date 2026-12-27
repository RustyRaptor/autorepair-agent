package main

import (
	"strings"
	"testing"
)

func TestRunStatusPrintsBudget(t *testing.T) {
	var buf strings.Builder
	Run([]string{"status"}, &buf)
	if !strings.Contains(buf.String(), "detect every 2h0m0s") {
		t.Fatalf("status output missing budget: %q", buf.String())
	}
	buf.Reset()
	Run(nil, &buf)
	if !strings.Contains(buf.String(), "no adapter") {
		t.Fatalf("bare run message: %q", buf.String())
	}
}
