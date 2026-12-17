package cmd

import (
	"flag"
	"io"
	"reflect"
	"testing"
)

func TestParseFlagsAnywhere(t *testing.T) {
	cases := []struct {
		args      []string
		ttl, note string
		json      bool
		wantArgs  []string
		done      bool
		wantCode  int
	}{
		{args: []string{"file:x", "--ttl", "5m", "--note", "after"}, ttl: "5m", note: "after", wantArgs: []string{"file:x"}},
		{args: []string{"--ttl", "5m", "file:x", "--note=n", "--json"}, ttl: "5m", note: "n", json: true, wantArgs: []string{"file:x"}},
		{args: []string{"general", "--", "--ttl", "1m"}, ttl: "30m", wantArgs: []string{"general", "--ttl", "1m"}},
		{args: []string{"--note", "--", "file:x", "--ttl", "5m"}, ttl: "5m", note: "--", wantArgs: []string{"file:x"}},
		{args: []string{"file:x", "-"}, ttl: "30m", wantArgs: []string{"file:x", "-"}},
		{args: []string{"file:x", "--ttl"}, done: true, wantCode: 2},
		{args: []string{"file:x", "--json=maybe"}, done: true, wantCode: 2},
		{args: []string{"file:x", "--nte", "typo"}, done: true, wantCode: 2},
		{args: []string{"file:x", "--help"}, done: true, wantCode: 0},
	}
	for _, c := range cases {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		ttl := fs.String("ttl", "30m", "")
		note := fs.String("note", "", "")
		js := fs.Bool("json", false, "")
		done, code := parseFlagsAnywhere(fs, c.args)
		if done != c.done || code != c.wantCode {
			t.Fatalf("%q: done=%v code=%d", c.args, done, code)
		}
		if done {
			continue
		}
		if *ttl != c.ttl || *note != c.note || *js != c.json || !reflect.DeepEqual(fs.Args(), c.wantArgs) {
			t.Fatalf("%q: ttl=%q note=%q json=%v args=%q", c.args, *ttl, *note, *js, fs.Args())
		}
	}
}

// Free-text commands keep stopping at the first argument, so message text is never a flag.
func TestParseFlagsStopsAtFirstArgument(t *testing.T) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	js := fs.Bool("json", false, "")
	if done, _ := parseFlags(fs, []string{"general", "run", "--json", "-h"}); done || *js || fs.NArg() != 4 {
		t.Fatalf("free text parsed as flags: json=%v args=%q", *js, fs.Args())
	}
}
