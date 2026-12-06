package explain

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/muratcanozdemir/nf-doctor/internal/command"
)

// Limits on what goes into a bundle, so that it stays small enough to attach.
const (
	bundleTasks    = 20       // failed tasks whose files are included
	bundleTail     = 200      // lines kept from the end of task logs
	bundleLogBytes = 20 << 20 // bytes kept from the end of the Nextflow log
)

// secrets are replaced in every file of a bundle. The patterns are for values
// that commonly end up in logs and scripts; they cannot find every secret.
var secrets = []struct {
	name string
	re   *regexp.Regexp
	with string
}{
	{"private key", regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`), "<redacted private key>"},
	{"AWS key ID", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), "<redacted>"},
	{"GitHub token", regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`), "<redacted>"},
	{"Authorization header", regexp.MustCompile(`(?i)(authorization:\s*(?:bearer|basic|token)\s+)\S+`), "${1}<redacted>"},
	{"password in a URL", regexp.MustCompile(`(://[^/\s:@]+:)[^@\s/]+@`), "${1}<redacted>@"},
	{"secret setting", regexp.MustCompile(`(?i)\b([A-Za-z0-9_.-]*(?:password|passwd|secret|token|api_?key|access_?key)[A-Za-z0-9_]*)(\s*[=:]\s*)(["']?)[^\s"']+`), "${1}${2}${3}<redacted>"},
}

// redact replaces secrets and counts what it replaced.
func redact(text string, counts map[string]int) string {
	for _, s := range secrets {
		text = s.re.ReplaceAllStringFunc(text, func(m string) string {
			counts[s.name]++
			return s.re.ReplaceAllString(m, s.with)
		})
	}
	return text
}

type bundleFile struct {
	name, about string
	data        []byte
	redacted    map[string]int
}

// writeBundle writes a gzipped tar archive for whoever looks into the run:
// the report, the log, what Slurm recorded and the failed tasks' files.
func writeBundle(path string, r *Report, run command.Runner) error {
	var files []bundleFile
	add := func(name, about, text string) {
		counts := map[string]int{}
		files = append(files, bundleFile{name, about, []byte(redact(text, counts)), counts})
	}

	var text strings.Builder
	r.WriteText(&text)
	add("report.txt", "what nf-doctor explain found", text.String())
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	add("report.json", "the same, as JSON", string(data))

	if log, err := tailBytes(r.Log, bundleLogBytes); err == nil {
		add("nextflow.log", "the Nextflow log (its last 20 MB at most)", log)
	}
	if config, err := os.ReadFile(filepath.Join(filepath.Dir(r.Log), "nextflow.config")); err == nil {
		add("nextflow.config", "nextflow.config from the log's directory, usually the launch directory", string(config))
	}

	var ids []string
	for _, a := range r.attempts {
		ids = append(ids, a.jobID)
	}
	if len(ids) > 0 {
		out, err := run(time.Minute, "sacct", "-P", "-j", strings.Join(ids, ","), "-o",
			"JobID,JobName,Partition,Account,QOS,State,ExitCode,Reason,AllocCPUS,ReqMem,MaxRSS,Timelimit,Elapsed,TotalCPU,Submit,Start,End,NodeList,WorkDir")
		add("sacct.txt", "what Slurm accounting recorded for the run's jobs", command.OneLine(out, err)+"\n"+out)
	}
	var cluster strings.Builder
	for _, c := range [][]string{
		{"sinfo", "--summarize"},
		{"scontrol", "show", "partition"},
		{"squeue", "--me", "--format=%i %j %T %r %P %l"},
	} {
		out, err := run(30*time.Second, c[0], c[1:]...)
		if err != nil {
			out = command.OneLine(out, err)
		}
		fmt.Fprintf(&cluster, "$ %s\n%s\n\n", strings.Join(c, " "), out)
	}
	add("cluster.txt", "partitions and your queued jobs, as Slurm reports them now", cluster.String())

	for _, f := range bundleFailures(r) {
		dir := "tasks/" + f.Job + "/"
		for _, name := range []string{".command.sh", ".command.run", ".exitcode", ".command.trace"} {
			if data, err := os.ReadFile(filepath.Join(f.WorkDir, name)); err == nil {
				add(dir+name, f.Task+": "+name, string(data))
			}
		}
		for _, name := range []string{".command.err", ".command.log", ".command.out"} {
			if text := tail(filepath.Join(f.WorkDir, name), bundleTail); text != "" {
				add(dir+name, fmt.Sprintf("%s: the last %d lines of %s", f.Task, bundleTail, name), text+"\n")
			}
		}
	}
	add("MANIFEST.txt", "this list", manifest(files))
	return writeTarGz(path, files)
}

// bundleFailures are the failures whose files go into a bundle: the one that
// stopped the run, the first of each group, and those a retry recovered.
func bundleFailures(r *Report) []Failure {
	var list []Failure
	if r.StoppedBy != nil {
		list = append(list, *r.StoppedBy)
	}
	for _, g := range r.Failures {
		list = append(list, g.First)
	}
	list = append(list, r.Recovered...)
	list = slices.DeleteFunc(list, func(f Failure) bool { return f.WorkDir == "" })
	return list[:min(len(list), bundleTasks)]
}

func manifest(files []bundleFile) string {
	var b strings.Builder
	b.WriteString("Written by nf-doctor explain -bundle.\n\n" +
		"Values that look like secrets were replaced with <redacted>: private keys, AWS key IDs,\n" +
		"GitHub tokens, Authorization headers, passwords in URLs, and settings whose name\n" +
		"contains password, secret, token or key. This cannot find every secret. User names,\n" +
		"host names and paths are kept, because they are what an admin needs. Read the files\n" +
		"before you share them.\n\n")
	for _, f := range files {
		fmt.Fprintf(&b, "%-40s %s", f.name, f.about)
		if n := sum(f.redacted); n > 0 {
			fmt.Fprintf(&b, " (%d redacted)", n)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "%-40s %s\n", "MANIFEST.txt", "this list")
	return b.String()
}

func sum(counts map[string]int) int {
	n := 0
	for _, c := range counts {
		n += c
	}
	return n
}

func tailBytes(path string, n int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // read-only
	if info, err := f.Stat(); err == nil && info.Size() > n {
		if _, err := f.Seek(-n, io.SeekEnd); err != nil {
			return "", err
		}
	}
	data, err := io.ReadAll(f)
	return string(data), err
}

func writeTarGz(path string, files []bundleFile) (err error) {
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(path) // a partial bundle is of no use
		}
	}()
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	root := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(path), ".gz"), ".tar") + "/"
	now := time.Now()
	for _, f := range files {
		if f.name == "MANIFEST.txt" {
			continue // written last, below
		}
		if err := writeEntry(tw, root+f.name, f.data, now); err != nil {
			return err
		}
	}
	for _, f := range files {
		if f.name == "MANIFEST.txt" {
			if err := writeEntry(tw, root+f.name, f.data, now); err != nil {
				return err
			}
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func writeEntry(tw *tar.Writer, name string, data []byte, at time.Time) error {
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), ModTime: at, Typeflag: tar.TypeReg}); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}
