package cmd

import (
	"flag"
	"io"
	"reflect"
	"testing"
)

func TestParseFlagsAcceptsFlagsAfterArguments(t *testing.T) {
	cases := []struct {
		args     []string
		ttl      string
		note     string
		json     bool
		wantArgs []string
		wantCode int
		done     bool
	}{
		{args: []string{"file:x", "--ttl", "5m", "--note", "after"}, ttl: "5m", note: "after", wantArgs: []string{"file:x"}},
		{args: []string{"--ttl", "5m", "file:x", "--note=n", "--json"}, ttl: "5m", note: "n", json: true, wantArgs: []string{"file:x"}},
		{args: []string{"general", "- done", "-x", "-"}, ttl: "30m", wantArgs: []string{"general", "- done", "-x", "-"}},
		{args: []string{"general", "--", "--ttl", "1m"}, ttl: "30m", wantArgs: []string{"general", "--ttl", "1m"}},
		{args: []string{"--", "--ttl", "1m"}, ttl: "30m", wantArgs: []string{"--ttl", "1m"}},
		{args: []string{"file:x", "--ttl"}, done: true, wantCode: 2},
		{args: []string{"file:x", "--json=maybe"}, done: true, wantCode: 2},
		{args: []string{"file:x", "--help"}, done: true, wantCode: 0},
		{args: []string{"file:x", "-h"}, done: true, wantCode: 0},
	}
	for _, c := range cases {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		ttl := fs.String("ttl", "30m", "")
		note := fs.String("note", "", "")
		js := fs.Bool("json", false, "")
		done, code := parseFlags(fs, c.args)
		if done != c.done || code != c.wantCode {
			t.Fatalf("%q: done=%v code=%d, want %v %d", c.args, done, code, c.done, c.wantCode)
		}
		if done {
			continue
		}
		if *ttl != c.ttl || *note != c.note || *js != c.json {
			t.Fatalf("%q: ttl=%q note=%q json=%v", c.args, *ttl, *note, *js)
		}
		if got := fs.Args(); !reflect.DeepEqual(got, c.wantArgs) && !(len(got) == 0 && len(c.wantArgs) == 0) {
			t.Fatalf("%q: args=%q, want %q", c.args, got, c.wantArgs)
		}
	}
}
