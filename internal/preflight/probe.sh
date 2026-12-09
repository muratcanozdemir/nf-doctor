#!/bin/sh
# Runs on a compute node. $1 is the work directory, $2 the image cache, $3 the
# configured container runOptions, $4 a file listing input files to read or "";
# further arguments are image files.
# Each line printed is STATUS|message.
echo "INFO|probe ran on $(hostname)"
check_dir() {
  if [ ! -d "$2" ]; then echo "FAIL|$1 $2 does not exist on this node"
  elif f=$(mktemp "$2/.nfd.XXXXXX" 2>/dev/null); then rm -f "$f"; echo "OK|$1 $2 is writable"
  else echo "FAIL|$1 $2 is not writable"; fi
}
check_dir "work directory" "$1"
check_dir "TMPDIR" "${TMPDIR:-/tmp}"
# Nextflow pulls images on the launch host; compute nodes only need to read them.
if [ -n "$2" ]; then
  if [ -d "$2" ] && [ -r "$2" ] && [ -x "$2" ]; then echo "OK|image cache $2 is readable"
  else echo "FAIL|image cache $2 is missing or not readable on this node"; fi
fi
if command -v apptainer >/dev/null; then echo "OK|apptainer found"
elif command -v singularity >/dev/null; then echo "OK|singularity found"
else echo "WARN|neither apptainer nor singularity on PATH (fine if you do not use containers)"; fi
if [ -n "$4" ]; then
  if [ ! -r "$4" ]; then echo "FAIL|the input list $4 is not readable on this node"
  else
    n=0 bad=0
    while IFS= read -r f; do
      n=$((n + 1))
      if [ ! -r "$f" ]; then
        bad=$((bad + 1))
        [ "$bad" -le 5 ] && echo "FAIL|input $f is not readable on this node"
      fi
    done < "$4"
    if [ "$bad" -gt 5 ]; then echo "FAIL|$((bad - 5)) more of the $n inputs are not readable on this node"
    elif [ "$bad" -eq 0 ]; then echo "OK|all $n input files of the dry run are readable"; fi
  fi
fi
opts=$3 # split into words on purpose where used below
shift 4
tool=$(command -v apptainer || command -v singularity)
# shellcheck disable=SC2086
for image; do
  name=$(basename "$image")
  if [ -z "$tool" ]; then echo "FAIL|this node cannot run containers"; break
  elif out=$("$tool" exec $opts "$image" /bin/bash -c true 2>&1); then echo "OK|$name runs here and has /bin/bash"
  elif "$tool" exec $opts "$image" /bin/sh -c true >/dev/null 2>&1; then
    echo "FAIL|$name has no usable /bin/bash, which Nextflow runs tasks with. Use an image that has it, or bind a static one: apptainer.runOptions = '-B /path/to/bash-static:/bin/bash' (singularity.runOptions with Singularity)"
  else echo "FAIL|$name does not run here: $(echo "$out" | tail -n 1)"
  fi
done
