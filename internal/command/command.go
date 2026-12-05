// Package command runs external programs.
package command

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// Runner executes a command and returns its combined output; tests replace it.
type Runner func(timeout time.Duration, name string, args ...string) (string, error)

// Run is the Runner that executes real programs.
func Run(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return strings.TrimSpace(string(out)), err
}

// OneLine folds output onto one line, falling back to the error text.
func OneLine(out string, err error) string {
	s := strings.Join(strings.Fields(out), " ")
	if s == "" && err != nil {
		return err.Error()
	}
	return s
}
