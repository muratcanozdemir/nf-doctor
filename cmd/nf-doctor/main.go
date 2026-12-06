// Command nf-doctor checks a Slurm site before a Nextflow run and explains failures after one.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/muratcanozdemir/nf-doctor/internal/command"
	"github.com/muratcanozdemir/nf-doctor/internal/explain"
	"github.com/muratcanozdemir/nf-doctor/internal/preflight"
)

// version is set by the release build.
var version = "dev"

const usage = `usage:
  nf-doctor preflight -work DIR [-partition p1,p2] [-cpus N] [-mem 8G] [-time 1:00:00] [-cache DIR]
                      [-account A] [-qos Q]
                      [-pipeline PATH [-profile NAME]]
  nf-doctor explain [-log .nextflow.log]
  nf-doctor version`

func main() {
	os.Exit(cli(os.Args[1:], os.Stdout, os.Stderr))
}

// cli returns the exit status: 0 nothing wrong, 1 problems found, 2 could not check.
func cli(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	var ok bool
	var err error
	switch args[0] {
	case "preflight":
		var o preflight.Options
		fs := flag.NewFlagSet("preflight", flag.ContinueOnError)
		fs.SetOutput(stderr)
		fs.StringVar(&o.Work, "work", "", "Nextflow work directory, on shared storage (required)")
		fs.StringVar(&o.Partitions, "partition", "", "comma-separated partitions (default: all)")
		fs.IntVar(&o.CPUs, "cpus", 0, "largest CPU request of any task")
		fs.StringVar(&o.Mem, "mem", "", "largest memory request, in sbatch syntax")
		fs.StringVar(&o.Time, "time", "", "longest time request, in sbatch syntax")
		fs.StringVar(&o.Cache, "cache", "", "image cache directory (default: as Nextflow resolves it)")
		fs.StringVar(&o.Account, "account", "", "Slurm account the pipeline submits under")
		fs.StringVar(&o.QOS, "qos", "", "Slurm QOS the pipeline requests")
		fs.StringVar(&o.Pipeline, "pipeline", "", "pipeline script or name; check its configuration and container images")
		fs.StringVar(&o.Profile, "profile", "", "Nextflow profile to use with -pipeline")
		fs.DurationVar(&o.PullTimeout, "pull-timeout", 10*time.Minute, "how long to wait for each image pull")
		fs.DurationVar(&o.Wait, "wait", preflight.DefaultWait, "how long to wait for each probe job")
		if fs.Parse(args[1:]) != nil {
			return 2
		}
		ok, err = preflight.Run(o, command.Run, stdout)
	case "explain":
		fs := flag.NewFlagSet("explain", flag.ContinueOnError)
		fs.SetOutput(stderr)
		log := fs.String("log", ".nextflow.log", "Nextflow log file")
		if fs.Parse(args[1:]) != nil {
			return 2
		}
		ok, err = explain.Run(*log, command.Run, stdout)
	case "version":
		fmt.Fprintln(stdout, version)
		return 0
	default:
		fmt.Fprintln(stderr, usage)
		return 2
	}
	switch {
	case err != nil:
		fmt.Fprintln(stderr, "nf-doctor:", err)
		return 2
	case !ok:
		return 1
	}
	return 0
}
