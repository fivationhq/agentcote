package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCLIHelpAndExamples(t *testing.T) {
	cases := [][]string{
		{"--help"},
		{"help"},
		{"help", "init"},
		{"init", "--help"},
		{"add", "--help"},
		{"enroll", "--help"},
		{"doctor", "--help"},
		{"help", "emit"},
		{"scan", "--help"},
	}

	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		code := runWithIO(args, strings.NewReader(""), &stdout, &stderr)
		if code != 0 {
			t.Fatalf("args %v: expected exit 0, got %d (stdout=%q stderr=%q)", args, code, stdout.String(), stderr.String())
		}
		combined := stdout.String() + stderr.String()
		if !strings.Contains(combined, "Usage:") {
			t.Fatalf("args %v: missing Usage: in help output:\n%s", args, combined)
		}
		if !strings.Contains(combined, "Examples:") {
			t.Fatalf("args %v: missing Examples: in help output:\n%s", args, combined)
		}
	}
}
