package main

import (
	"flag"
	"io"
	"testing"
)

func TestExitStatus(t *testing.T) {
	for _, c := range []struct {
		args []string
		want int
	}{
		{nil, 2},
		{[]string{"nonsense"}, 2},
		{[]string{"preflight"}, 2},
		{[]string{"explain", "-log", "no-such-file"}, 2},
		{[]string{"version"}, 0},
		{[]string{"explain", "no-such-file"}, 2},
		{[]string{"explain", "a.log", "b.log"}, 2},
		{[]string{"preflight", "main.nf", "-work", "/tmp"}, 2},
		{[]string{"explain", "no-such-file", "-json"}, 2},
		{[]string{"explain", "-bogus"}, 2},
		{[]string{"usage", "no-such-file"}, 2},
		{[]string{"usage", "-min-tasks", "x"}, 2},
		{[]string{"preflight", "-work", "/tmp", "-images", "some"}, 2},
		{[]string{"usage", "-json", "-csv", "a.log"}, 2},
	} {
		if got := cli(c.args, io.Discard, io.Discard); got != c.want {
			t.Errorf("%v: exit %d, want %d", c.args, got, c.want)
		}
	}
}

func TestFlagsAfterArguments(t *testing.T) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	json := fs.Bool("json", false, "")
	n := fs.Int("n", 0, "")
	args, err := parse(fs, []string{"a.log", "-json", "b.log", "-n", "3"})
	if err != nil || !*json || *n != 3 || len(args) != 2 || args[0] != "a.log" || args[1] != "b.log" {
		t.Errorf("%v %v %v %v", args, err, *json, *n)
	}
}
