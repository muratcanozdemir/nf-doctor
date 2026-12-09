// Package advice recognises error messages of Slurm, Nextflow and tasks, and
// says what to do about them. Fixes never suggest growing a request on retry.
package advice

import (
	"regexp"
	"slices"
	"strings"
)

// Advice is what an error means and what to do about it.
type Advice struct {
	Cause string
	Fix   string
}

type rule struct {
	pattern *regexp.Regexp
	Advice
}

func r(pattern, cause, fix string) rule {
	return rule{regexp.MustCompile(`(?i)` + pattern), Advice{cause, fix}}
}

const associations = "`sacctmgr -nP show assoc user=$USER format=account,partition,qos`"

// What sbatch says when it refuses a job.
var sbatch = []rule{
	r(`mutually exclusive`, "Two memory options were given to sbatch.",
		"Remove --mem-per-cpu or --mem-per-gpu from clusterOptions and use the memory directive; for per-CPU memory set executor.perCpuMemAllocation = true."),
	r(`invalid account|account specification required`, "Slurm does not accept the account, or needs one.",
		"List yours with "+associations+" and set process.clusterOptions = '--account=NAME'. If none fits, ask your cluster admins."),
	r(`invalid qos`, "Slurm does not accept the QOS.",
		"List the ones you may use with "+associations+". If the one you need is missing, ask your cluster admins."),
	r(`invalid partition`, "The partition does not exist, or is not open to you.",
		"List partitions with `sinfo -o %R` and set process.queue to one of them."),
	r(`invalid feature`, "A node feature asked for with -C or --constraint does not exist there.",
		"List features with `sinfo -o '%R %f'` and correct or remove the constraint in clusterOptions."),
	r(`invalid generic resource|gres`, "A generic resource, such as a GPU, is not offered there.",
		"List them with `sinfo -o '%R %G'` and correct clusterOptions or the queue."),
	r(`node configuration is not available|memory specification can ?not be satisfied`, "No node of the partition is large enough for the request.",
		"Compare it with `sinfo -o '%R %c %m'` (CPUs, MB). Lower cpus or memory, use a partition with larger nodes, or cap requests with process.resourceLimits."),
	r(`violates accounting/QOS policy|QOS[A-Za-z]*Limit|Assoc[A-Za-z]*Limit`, "The request is over a limit of your account or QOS.",
		"See your limits with "+associations+" and `sacctmgr show qos`; lower the request or ask your cluster admins."),
	r(`ClusterName needs to be specified|unable to contact slurm controller`, "The Slurm client on this host is not configured or cannot reach the controller.",
		"Check SLURM_CONF and the loaded modules where Nextflow runs; a module or profile may change them."),
}

// What Nextflow says when it stops.
var nextflow = []rule{
	// Before the errors it is the reason for: a file not staged, or not included.
	r(`PKIX path building failed`, "Java does not trust the server's TLS certificate, often because of a site proxy.",
		"Add the site's certificate to a Java trust store and set NXF_OPTS='-Djavax.net.ssl.trustStore=FILE'; ask your admins for the certificate."),
	r(`cannot read config file include`, "Nextflow could not read an included configuration file.",
		"Check the includeConfig path or URL from the host that runs Nextflow; behind a proxy, set HTTPS_PROXY there."),
	r(`input file name collision`, "Two input files of a task have the same name.",
		"Look for repeated file names or sample rows in the samplesheet; in your own pipeline, give the inputs different names with stageAs."),
	r(`unable to acquire lock on session`, "Another Nextflow uses this launch directory's session, or one that was killed still holds it.",
		"Look for it with `ps -fu $USER | grep nextflow` and in squeue, on every host you launch from, and stop it; or launch from another directory."),
	r(`unknown config attribute`, "A configuration file or the pipeline reads a setting that does not exist.",
		"Check the spelling of the setting Nextflow names, and that your configuration is for this pipeline revision."),
	r(`remote resource not found|cannot find revision`, "The pipeline has no such revision, or the repository name is wrong.",
		"List its revisions with `nextflow info PIPELINE` and check the name and -r."),
	r(`unknown configuration profile`, "The pipeline and your configuration define no profile of that name.",
		"List them with `nextflow config PIPELINE -show-profiles`, for the revision you run."),
	r(`unable to parse config`, "A configuration file has a syntax error.",
		"Fix the line Nextflow names. Curly quotes pasted from a web page or document are a common cause."),
	r(`already defined`, "A process or workflow name is defined or included twice.",
		"Remove the second include, or give it another name: include { NAME as OTHER }."),
	r(`no such (variable|property)`, "The pipeline's code uses a variable that was not set.",
		"Check which parameter skips or enables that step. If the parameters are right, report it to the pipeline's authors."),
	r(`missing output file`, "The script succeeded but did not write a file its output declares.",
		"Compare the output declaration with the files in the task's work directory; mark it optional: true only if it may be absent."),
	r(`path value cannot be null`, "A process was given an empty value where it needs a file.",
		"Check that the samplesheet columns and parameters that feed this process are filled in."),
	r(`can't stage file`, "Nextflow could not fetch an input file.",
		"Check the path or URL from the host that runs Nextflow; behind a proxy, set HTTPS_PROXY there."),
	r(`failed to (create publish directory|publish file)`, "Nextflow could not write to the publish directory.",
		"Point --outdir (or publishDir) at a directory you can write to from the host that runs Nextflow."),
	r(`could not load nf-core/config`, "Nextflow could not fetch the nf-core institutional profiles.",
		"On a host without internet access, copy nf-core/configs locally and pass --custom_config_base DIR."),
	r(`validation of pipeline parameters failed|samplesheet validation|missing required param`, "The pipeline rejected a parameter or the samplesheet.",
		"Correct what the validation messages name; `nextflow run PIPELINE --help` lists the parameters."),
	r(`no such file or directory`, "A file the pipeline was given does not exist on this host.",
		"Check the path in your parameters, samplesheet or configuration."),
}

// What a failed task writes to its standard error.
var task = []rule{
	r(`no space left on device`, "A filesystem filled up.",
		"Check `df -h` for the work directory and TMPDIR on the node, then free space or move them."),
	r(`disk quota exceeded`, "A disk quota was reached.",
		"Free space, for example old work directories with `nextflow clean`, or ask for a larger quota."),
	r(`cannot connect to the docker daemon|failed to connect to the docker API`, "The task needs Docker, which is not running or not open to you on the node.",
		"On a cluster, enable Apptainer or Singularity instead of Docker, for example with -profile apptainer or singularity."),
	r(`FATAL:.*(container creation failed|while making image from oci registry)`, "Apptainer or Singularity could not set up the container.",
		"Point APPTAINER_CACHEDIR and APPTAINER_TMPDIR (or the SINGULARITY ones) to large writable directories; read the FATAL line for the rest."),
	r(`java\.lang\.OutOfMemoryError`, "A Java tool ran out of heap, which is not the same as the job's memory limit.",
		"Raise the tool's -Xmx, keeping it below the process memory; raise memory too if -Xmx is already near it."),
	r(`illegal instruction`, "The program uses CPU instructions this node does not have.",
		"Compare `lscpu` on this node and one where it works; restrict the process to such nodes with a constraint, or use another build."),
	r(`read-only file system`, "The task wrote to a read-only location, often inside the container.",
		"Write inside the work directory or TMPDIR, or bind a writable directory with apptainer.runOptions (singularity.runOptions with Singularity)."),
	r(`ln: failed to create symbolic link .*(operation not supported|operation not permitted)`, "The filesystem of the work directory does not support symbolic links.",
		"Move the work directory to a filesystem that does, or set process.stageInMode = 'copy'."),
	r(`ln: failed to create symbolic link .*file exists`, "Two files of the task would have the same name.",
		"Look for repeated file names among the inputs; in your own pipeline, use stageAs."),
	r(`cannot be used multiple times|duplicate parameter`, "A tool was given the same option twice.",
		"Check ext.args and any extra_..._args parameter for an option the pipeline already sets."),
	r(`UnicodeDecodeError.*byte 0x8b in position 1`, "A gzip-compressed file was read as text.",
		"Decompress the input this step reads, or give the parameter an uncompressed file."),
	r(`ModuleNotFoundError: No module named`, "A Python module is missing from the task's container or environment.",
		"Check the container of this process; your own modules must be in the image or on PYTHONPATH inside it."),
	r(`cannot allocate memory`, "A program asked for more memory than it could get.",
		"Raise the process memory, or lower the memory the tool is told to use."),
	r(`permission denied`, "The task was refused access to a file.",
		"Check the owner and mode of the path in the message, on the node and inside the container."),
}

// What the standard error says when a command could not be run at all, which
// is exit 126 or 127.
var command = []rule{
	r(`\$'\\r': command not found|\\r['’]?: No such file or directory|\r: No such file|^['’]: No such file or directory|bad interpreter:.*\^M`, "A script has Windows line endings.",
		"Convert it with `dos2unix` or `sed -i 's/\\r$//'`, and set git's core.autocrlf to input."),
	// As bash 5.2 puts it when the interpreter line names no program.
	r(`cannot execute: required file not found`, "A script's first line names a program that is not there; Windows line endings do this.",
		"Check the #! line of the script, and its line endings with `file SCRIPT`; convert with `dos2unix`."),
	r(`error while loading shared libraries`, "A program cannot load a library it needs: its container or environment is incomplete.",
		"Use another version of the process's container, or install the library it names."),
	r(`cannot execute binary file`, "The program is built for another CPU architecture, or the image's entrypoint is in the way.",
		"Compare `uname -m` on the node with the image's architecture, and check for an ENTRYPOINT in the image."),
}

func match(rules []rule, text string) (Advice, bool) {
	for _, rule := range rules {
		if rule.pattern.MatchString(text) {
			return rule.Advice, true
		}
	}
	return Advice{}, false
}

// Sbatch explains why sbatch refused a job.
func Sbatch(message string) (Advice, bool) { return match(sbatch, message) }

// Nextflow explains why Nextflow stopped.
func Nextflow(message string) (Advice, bool) { return match(nextflow, message) }

// Task explains the standard error of a failed task. The last line that
// matches wins, being the closest to the failure.
func Task(stderr string) (Advice, bool) {
	for _, line := range slices.Backward(strings.Split(stderr, "\n")) {
		if a, ok := match(task, line); ok {
			return a, true
		}
	}
	return Advice{}, false
}

// Command explains why a command could not be run.
func Command(stderr string) (Advice, bool) {
	for _, line := range slices.Backward(strings.Split(stderr, "\n")) {
		if a, ok := match(command, line); ok {
			return a, true
		}
	}
	return Advice{}, false
}
