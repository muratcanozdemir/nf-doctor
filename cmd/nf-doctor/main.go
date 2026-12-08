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
                      [-pipeline PATH [-revision R] [-profile NAME] [-params-file FILE] [-c FILE]...]
  nf-doctor explain [-json] [-bundle FILE.tar.gz] [LOG]   (default .nextflow.log)
  nf-doctor usage [-json] [-min-tasks N] [LOG...]         what your runs used against their requests
  nf-doctor usage -site [-since now-7days] [-until now] [-user u1,u2] [-account a1,a2] [-json] [-min-tasks N]
                                                          the same for every user's Nextflow jobs, for admins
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
		fs.StringVar(&o.Revision, "revision", "", "revision of a pipeline from a repository, as nextflow run -r")
		fs.StringVar(&o.ParamsFile, "params-file", "", "pipeline parameters for the dry run, as for nextflow run")
		fs.Func("c", "extra Nextflow configuration file, as nextflow run -c; may be repeated", func(file string) error {
			o.Configs = append(o.Configs, file)
			return nil
		})
		fs.IntVar(&o.Attempts, "attempts", 2, "attempts per task whose requests are checked, as retries often ask for more")
		fs.DurationVar(&o.DryRunTimeout, "dry-run-timeout", 15*time.Minute, "how long the dry run with stubs may take")
		fs.DurationVar(&o.PullTimeout, "pull-timeout", 10*time.Minute, "how long to wait for each image pull")
		fs.StringVar(&o.Images, "images", preflight.ImagesAll, "which images to pull: all, or reached (only those of processes the dry run reached)")
		fs.DurationVar(&o.Wait, "wait", preflight.DefaultWait, "how long to wait for each probe job")
		if fs.Parse(args[1:]) != nil {
			return 2
		}
		if fs.NArg() > 0 {
			// Flags after an argument would otherwise be ignored without a word.
			fmt.Fprintf(stderr, "nf-doctor: preflight takes no arguments, got %q; give the pipeline with -pipeline\n", fs.Args())
			return 2
		}
		if len(o.Configs) > 0 && o.Pipeline == "" {
			fmt.Fprintln(stderr, "nf-doctor: -c goes with -pipeline")
			return 2
		}
		if o.Images != preflight.ImagesAll && o.Images != preflight.ImagesReached {
			fmt.Fprintf(stderr, "nf-doctor: -images is all or reached, not %q\n", o.Images)
			return 2
		}
		ok, err = preflight.Run(o, command.Run, stdout)
	case "explain":
		fs := flag.NewFlagSet("explain", flag.ContinueOnError)
		fs.SetOutput(stderr)
		var o explain.Options
		fs.StringVar(&o.Log, "log", ".nextflow.log", "Nextflow log file; may also be given as the only argument")
		fs.BoolVar(&o.JSON, "json", false, "write the report as JSON")
		fs.StringVar(&o.Bundle, "bundle", "", "also write a support bundle (.tar.gz) for the cluster admins to this path")
		logs, perr := parse(fs, args[1:])
		if perr != nil {
			return 2
		}
		switch len(logs) {
		case 0:
		case 1:
			o.Log = logs[0]
		default:
			fmt.Fprintf(stderr, "nf-doctor: explain takes one log file, got %q\n", logs)
			return 2
		}
		ok, err = explain.Run(o, command.Run, stdout)
	case "usage":
		fs := flag.NewFlagSet("usage", flag.ContinueOnError)
		fs.SetOutput(stderr)
		var o explain.UsageOptions
		fs.BoolVar(&o.JSON, "json", false, "write the summary as JSON")
		fs.BoolVar(&o.CSV, "csv", false, "write the process table as CSV, for a spreadsheet")
		fs.IntVar(&o.MinTasks, "min-tasks", 3, "suggest settings only for processes with at least this many successful tasks")
		fs.BoolVar(&o.Site, "site", false, "read every user's Nextflow jobs from Slurm's accounting instead of logs (for admins)")
		fs.StringVar(&o.Since, "since", explain.DefaultSince, "with -site: start of the period, as sacct -S takes it")
		fs.StringVar(&o.Until, "until", "now", "with -site: end of the period, as sacct -E takes it")
		fs.StringVar(&o.Users, "user", "", "with -site: only these users, comma-separated")
		fs.StringVar(&o.Accounts, "account", "", "with -site: only these Slurm accounts, comma-separated")
		logs, perr := parse(fs, args[1:])
		if perr != nil {
			return 2
		}
		switch {
		case o.JSON && o.CSV:
			fmt.Fprintln(stderr, "nf-doctor: -json and -csv: choose one")
			return 2
		case o.Site && len(logs) > 0:
			fmt.Fprintf(stderr, "nf-doctor: usage -site reads Slurm's accounting and takes no logs, got %q\n", logs)
			return 2
		case !o.Site && (o.Users != "" || o.Accounts != "" || o.Since != explain.DefaultSince || o.Until != "now"):
			fmt.Fprintln(stderr, "nf-doctor: -since, -until, -user and -account go with -site")
			return 2
		case !o.Site && len(logs) == 0:
			logs = []string{".nextflow.log"}
		}
		o.Logs = logs
		err = explain.Usage(o, command.Run, stdout)
		ok = err == nil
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

// parse parses flags that may come before or after the positional arguments,
// which it returns: the flag package alone stops at the first argument and
// would ignore the flags after it.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return positional, nil
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}
