package preflight

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/muratcanozdemir/nf-doctor/internal/command"
)

// pipelineInfo is what Nextflow says about a pipeline in the launch directory.
type pipelineInfo struct {
	images    []string
	inspected map[string]string // image of each process inspect found a container for, by simple name
	config    map[string]string // flattened configuration
}

// inspectPipeline reads the pipeline's configuration and containers. Nextflow's
// cache and plugin state, the work directory inspect creates and any reports
// written to params.outdir go to scratch, not the launch directory.
func inspectPipeline(o Options, scratch string, run command.Runner) (pipelineInfo, error) {
	pipeline, profile, revision := o.Pipeline, o.Profile, o.Revision
	env := []string{"NXF_CACHE_DIR=" + filepath.Join(scratch, "inspect"), "NXF_WORK=" + filepath.Join(scratch, "inspect-work"), nxfOpts(), "nextflow"}
	inspect := append(slices.Clone(env), "-q", "inspect", pipeline, "-format", "json")
	config := slices.Clone(env)
	for _, file := range o.Configs {
		config = append(config, "-c", file) // before the command: config has no -c
	}
	config = append(config, "-q", "config", pipeline, "-flat")
	for _, file := range o.Configs {
		inspect = append(inspect, "-c", file)
	}
	if revision != "" { // nextflow config has no -r: it reads the checked-out revision
		inspect = append(inspect, "-r", revision)
	}
	if o.ParamsFile != "" {
		inspect = append(inspect, "-params-file", o.ParamsFile)
	}
	inspect = append(inspect, "--outdir", filepath.Join(scratch, "inspect-outdir"))
	if profile != "" {
		inspect = append(inspect, "-profile", profile)
		config = append(config, "-profile", profile)
	}
	var info pipelineInfo
	// Configuration first: it is still worth reporting on if inspect fails.
	out, err := run(2*time.Minute, "env", config...)
	if err != nil {
		return info, fmt.Errorf("nextflow config: %w: %s", err, out)
	}
	info.config = parseConfig(out)
	out, err = run(5*time.Minute, "env", inspect...)
	if err != nil {
		return info, fmt.Errorf("nextflow inspect: %w: %s", err, out)
	}
	info.images, info.inspected, err = parseInspect(out)
	return info, err
}

// parseConfig reads the output of `nextflow config -flat`.
func parseConfig(out string) map[string]string {
	config := map[string]string{}
	for line := range strings.SplitSeq(out, "\n") {
		if key, value, found := strings.Cut(line, " = "); found {
			config[key] = strings.Trim(strings.TrimSpace(value), "'")
		}
	}
	return config
}

// setting returns an option of the container engine the configuration enables,
// as Nextflow ignores the other's. With neither enabled, either will do.
func (p pipelineInfo) setting(name string) string {
	for _, engine := range []string{"apptainer", "singularity"} {
		if p.config[engine+".enabled"] == "true" {
			return p.config[engine+"."+name]
		}
	}
	if v := p.config["apptainer."+name]; v != "" {
		return v
	}
	return p.config["singularity."+name]
}

// cacheDir picks the image cache as Nextflow does: the flag stands in for an
// explicit choice, then configuration, then the environment, then the work dir.
func cacheDir(flag string, p pipelineInfo, work string) (string, error) {
	kind := "apptainer"
	if p.config["singularity.enabled"] == "true" {
		kind = "singularity"
	}
	dir := cmp.Or(flag, p.setting("cacheDir"),
		os.Getenv("NXF_"+strings.ToUpper(kind)+"_CACHEDIR"), filepath.Join(work, "singularity"))
	return filepath.Abs(dir)
}

// writable reports whether files can be created in dir, or in its closest
// existing parent when Nextflow would have to create it.
func writable(dir string) bool {
	for {
		if _, err := os.Stat(dir); err == nil || filepath.Dir(dir) == dir {
			break
		}
		dir = filepath.Dir(dir)
	}
	f, err := os.CreateTemp(dir, ".nfd.*")
	if err != nil {
		return false
	}
	return errors.Join(f.Close(), os.Remove(f.Name())) == nil
}

// parseInspect returns the images and the processes inspect found them for.
// inspect builds processes from the script alone, so a container set in the
// configuration is not among them.
func parseInspect(out string) ([]string, map[string]string, error) {
	// Nextflow may print notices around the JSON.
	start := strings.Index(out, "{")
	var doc struct {
		Processes []struct{ Name, Container string }
	}
	if start < 0 {
		return nil, nil, fmt.Errorf("nextflow inspect printed no JSON: %s", out)
	}
	if err := json.NewDecoder(strings.NewReader(out[start:])).Decode(&doc); err != nil {
		return nil, nil, fmt.Errorf("reading nextflow inspect output: %w", err)
	}
	var images []string
	found := map[string]string{}
	for _, p := range doc.Processes {
		if p.Container != "" {
			images = append(images, p.Container)
			found[simpleName(p.Name)] = p.Container
		}
	}
	slices.Sort(images)
	return slices.Compact(images), found, nil
}

// reachedImages keeps the images of the processes the dry run created tasks
// for, and returns the others, which only processes it did not reach use.
func reachedImages(info pipelineInfo, d dryRun) (kept, skipped []string) {
	reached := map[string]bool{}
	for name := range d.requests {
		reached[simpleName(name)] = true
	}
	for name, image := range info.inspected {
		if reached[name] {
			kept = append(kept, image)
		}
	}
	slices.Sort(kept)
	kept = slices.Compact(kept)
	for _, image := range info.images {
		if !slices.Contains(kept, image) {
			skipped = append(skipped, image)
		}
	}
	return kept, skipped
}

// notPulled drops from the skipped images those pulled after all: the dry run
// may name one of them with its registry, where inspect did not.
func notPulled(skipped, pulled []string, registry string) []string {
	return slices.DeleteFunc(skipped, func(image string) bool {
		return slices.Contains(pulled, withRegistry(image, registry))
	})
}

// simpleName is a process name without the workflows it is called from.
func simpleName(process string) string {
	return process[strings.LastIndex(process, ":")+1:]
}

// cacheName is the file name Nextflow gives an image in its cache directory.
func cacheName(image string) string {
	// As SingularityCache.simpleName in Nextflow 25.10.0.
	name := image
	if _, rest, found := strings.Cut(image, "://"); found {
		name = rest
	}
	ext := ".img"
	switch {
	case strings.Contains(name, ".sif:"):
		ext, name = ".sif", strings.ReplaceAll(name, ".sif:", "-")
	case strings.HasSuffix(name, ".sif"):
		ext, name = ".sif", strings.TrimSuffix(name, ".sif")
	}
	return strings.NewReplacer(":", "-", "/", "-").Replace(name) + ext
}

var imageURL = regexp.MustCompile(`^[^/:. ]+://`)

// withRegistry puts apptainer.registry (or singularity.registry) in front of
// an image name that names no registry, as Nextflow does: nf-core sets it to
// quay.io, where biocontainers/fastqc:0.12.1 is; Docker Hub does not have it.
// A name names a registry when its first part has a "." or ":", as in
// quay.io/biocontainers/fastqc or localhost:5000/tool.
func withRegistry(image, registry string) string {
	if registry == "" || filepath.IsAbs(image) || imageURL.MatchString(image) {
		return image
	}
	if first, _, found := strings.Cut(image, "/"); found && strings.ContainsAny(first, ".:") {
		return image
	}
	return strings.TrimSuffix(registry, "/") + "/" + image
}

// checkImages does what Nextflow does before submitting tasks: find each image
// in the cache, or pull it on this host. It returns the usable image files
// so the probe can run them on a compute node.
func checkImages(images []string, cache, dir string, timeout time.Duration, run command.Runner, report func(string, string)) (files []string) {
	tool := "apptainer"
	if _, err := run(30*time.Second, tool, "--version"); err != nil {
		tool = "singularity"
		if _, err := run(30*time.Second, tool, "--version"); err != nil {
			report("FAIL", "neither apptainer nor singularity works on this host, so images cannot be pulled")
			return nil
		}
	}
	cacheWarned := false
	for _, image := range images {
		if filepath.IsAbs(image) {
			if _, err := os.Stat(image); err != nil {
				report("FAIL", "local image is missing: "+image)
			} else {
				report("OK", "local image exists: "+image)
				files = append(files, image)
			}
			continue
		}
		cached := filepath.Join(cache, cacheName(image))
		if _, err := os.Stat(cached); err == nil {
			report("OK", "already cached: "+image)
			files = append(files, cached)
			continue
		}
		if !cacheWarned && !writable(cache) {
			report("FAIL", "images are not cached and "+cache+" is not writable on this host, so Nextflow cannot store them")
			cacheWarned = true
		}
		source := image
		if !strings.Contains(source, "://") {
			source = "docker://" + source
		}
		file := filepath.Join(dir, cacheName(image))
		out, err := run(timeout, tool, "pull", "--disable-cache", file, source)
		if err != nil {
			report("FAIL", "cannot pull "+image+": "+pullError(out, err))
			continue
		}
		report("OK", "pulled "+image)
		files = append(files, file)
	}
	return files
}

// pullError picks the line that says why out of apptainer's output.
func pullError(out string, err error) string {
	for line := range strings.SplitSeq(out, "\n") {
		if strings.Contains(line, "FATAL:") {
			return strings.Join(strings.Fields(line), " ")
		}
	}
	return command.OneLine(out, err)
}
