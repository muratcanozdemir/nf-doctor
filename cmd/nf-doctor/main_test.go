package main

import (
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
	} {
		if got := cli(c.args, io.Discard, io.Discard); got != c.want {
			t.Errorf("%v: exit %d, want %d", c.args, got, c.want)
		}
	}
}
