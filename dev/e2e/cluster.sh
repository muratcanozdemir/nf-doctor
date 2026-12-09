#!/usr/bin/env bash
# Runs as alice on nfd-node1. Phases that need root on the cluster are driven by ../e2e.sh.
# Functions here are run through expect, which shellcheck cannot follow.
# shellcheck disable=SC2317,SC2329,SC2001,SC2016
set -uo pipefail
D=/shared/alice/e2e
cd "$D" || exit 1
fails=0

# expect NAME STATUS REGEX... -- COMMAND
expect() {
  local name=$1 want=$2 out status; shift 2
  local patterns=()
  while [[ $1 != -- ]]; do patterns+=("$1"); shift; done
  shift
  out=$("$@" </dev/null 2>&1); status=$?
  local bad=''
  [[ $status == "$want" ]] || bad="exit $status, want $want"
  for p in "${patterns[@]}"; do
    if [[ $p == '!'* ]]; then ! grep -qE -- "${p:1}" <<<"$out" || bad+="; unwanted /${p:1}/"
    else grep -qE -- "$p" <<<"$out" || bad+="; missing /$p/"; fi
  done
  if [[ -z $bad ]]; then echo "ok    $name"
  else echo "FAIL  $name: $bad"; sed 's/^/      /' <<<"$out"; fails=$((fails + 1)); fi
}

nf() { # nf LOGNAME args...
  local log=$1 start=$SECONDS status; shift
  timeout 500 nextflow -c base.config -log "$log.log" run "$@" </dev/null >"$log.out" 2>&1; status=$?
  echo "$log $((SECONDS - start))s" >> times.txt
  return $status
}
# Slurm settings for the tests only: Nextflow notices a job that left the queue within
# seconds, not after a minute plus 270 s of waiting for its .exitcode file.
base_config() {
  printf "process.executor='slurm'\nexecutor.queueStatInterval='5 sec'\nexecutor.exitReadTimeout='20 sec'\n" > base.config
}
# together N CMD...: run CMD in the background, keeping at most N running.
together() {
  local n=$1; shift
  while (( $(jobs -rp | wc -l) >= n )); do wait -n; done
  "$@" &
}
task() { nf "$1" main.nf --w "$1"; }
explain() { nf-doctor explain -log "$1.log"; }
preflight() { nf-doctor preflight -work "$D" "$@" | grep -v slurmstepd; return "${PIPESTATUS[0]}"; }
wait_running() { until squeue -h -t R -n "$1" | grep -q .; do sleep 2; done; }
# wait_reason JOBNAME REASON: until Slurm gives the pending reason, for at most 2 minutes.
wait_reason() { for _ in $(seq 60); do squeue -h -n "$1" -o %r | grep -q "$2" && return; sleep 2; done; }
bundle() { rm -f "$1.tar.gz"; nf-doctor explain -bundle "$1.tar.gz" "$1.log" >/dev/null; tar tzf "$1.tar.gz"; }

case ${1:?phase} in
tasks)
  base_config; rm -f times.txt
  # Independent runs, three at a time: each is mostly Nextflow starting and waiting.
  printf "process.array=2\n" > array.config
  printf "process.executor='local'\n" > local.config
  for w in oom bad noexec exit3 slow timeout big killed full flaky stubborn many same cascade; do together 3 task "$w"; done
  together 3 nf array main.nf --w array -c array.config
  together 3 nf local main.nf --w ok -c local.config
  wait
  # Last before -resume, which takes up the most recent run.
  task ok
  cp ok.log first.log; nf cached main.nf --w ok -resume
  expect "out of memory"          1 'Ran out of memory' "withName: 'OOM' \\{ memory = '256 MB' \\}" -- explain oom
  expect "command not found"      1 "not on the task's PATH" -- explain bad
  expect "not executable"         1 'could not be executed' -- explain noexec
  expect "tool error"             1 'script exited 3' -- explain exit3
  expect "pre-timeout signal"     1 'SIGUSR2' -- explain slow
  expect "TIMEOUT state"          1 'Hit the time limit' 'slurm: TIMEOUT' 'time: limit 00:01:00' "withName: 'TIMEOUT' \\{ time = '10m' \\}" -- explain timeout
  expect "first failure, cascade" 1 'stopped because FAILFAST failed' '2 task\(s\) were cancelled when Nextflow stopped' '!Other failures' -- explain cascade
  expect "rejected submission"    1 'Slurm rejected' -- explain big
  expect "killed, no .exitcode"   1 'signal 9' '.exitcode: missing' -- explain killed
  expect "disk full"              1 'filesystem filled up' -- explain full
  expect "recovered by retry"     0 'succeeded on retry' -- explain flaky
  expect "retries exhausted"      1 'script exited 1' '!succeeded on retry' -- explain stubborn
  expect "same name, retried"     1 'SAME failed 2 times this way' 'SAME \(same\) \(job [0-9]+\) failed, then succeeded on retry' -- explain same
  expect "several failures"       1 'MANY \(2\)' 'MANY \(3\)' '!MANY \(1\) \(job' -- explain many
  expect "success"                0 'No failed Slurm jobs' -- explain first
  expect "all cached"             0 'all 1 tasks were cached' -- explain cached
  expect "job array element"      1 'MANY \(2\) \(job [0-9]+_[01]\)' 'script exited 3' '!MANY \(1\) \(job' -- explain array
  expect "local executor"         2 'none through Slurm' -- explain local
  nf sleep main.nf --w sleep & run=$!
  wait_running nf-SLEEPER
  cp sleep.log running.log
  expect "still running"          2 'still pending or running' -- explain running
  scancel -n nf-SLEEPER; wait $run
  expect "cancelled"              1 'job was cancelled' 'slurm: CANCELLED' -- explain sleep
  # The Nextflow process dies while its job runs: the log just stops.
  nohup timeout 500 nextflow -c base.config -log headless.log run main.nf --w sleep </dev/null >headless.out 2>&1 &
  wait_running nf-SLEEPER
  pkill -9 -f 'headless.log'; sleep 2
  expect "log may still grow"     2 'still pending or running' '!without Nextflow finishing' -- explain headless
  touch -d '-20 minutes' headless.log
  expect "Nextflow process lost"  1 'without Nextflow finishing' 'still running unattended' -- explain headless
  scancel -n nf-SLEEPER
  # Pending jobs: one that never starts, one held.
  nf stuck main.nf --w stuck & run=$!
  wait_reason nf-STUCK PartitionTimeLimit; wait_reason nf-HELD JobHeldUser
  expect "stuck job"              1 'STUCK \(job [0-9]+\) will not start: Slurm holds it for PartitionTimeLimit' \
                                    'HELD \(job [0-9]+\) is pending for JobHeldUser: held by its owner' -- explain stuck
  scancel -n nf-STUCK; scancel -n nf-HELD; wait $run
  expect "json report"            1 '"result": "failed"' '"slurm_state": "OUT_OF_MEMORY"' '"memory": "256 MB"' -- nf-doctor explain -json oom.log
  expect "support bundle"         0 'oom/report.json' 'oom/tasks/[0-9]+/.command.sh' 'oom/sacct.txt' 'oom/MANIFEST.txt' -- bundle oom
  expect "usage"                  0 'Reserved and not used' 'OK ' -- nf-doctor usage first.log many.log
  expect "stray argument"         2 'takes no arguments' -- nf-doctor preflight main.nf -work "$D"
  expect "log as argument"        1 'script exited 3' -- nf-doctor explain exit3.log
  sed 's/jobId: [0-9]*;/jobId: 1;/' exit3.log > stale.log
  expect "reused job ID"          2 'another run' -- explain stale
  # Without logs, from accounting: alice sees only her own jobs here, and is told so.
  expect "usage: site"            0 'alice +MANY' 'By user, and by the work directory' 'By Slurm account:' '^  lab +1 +[0-9]+ ' '^ +/shared/alice/e2e.*/work +[0-9]+ ' "Every job found is alice's" -- nf-doctor usage -site -since now-1days
  expect "usage: csv"             0 '^user,process,selector,tasks,' '^alice,MANY,MANY,' -- nf-doctor usage -site -since now-1days -csv
  expect "usage: site, one user"  0 'alice +MANY' "!Every job found" -- nf-doctor usage -site -since now-1days -user alice
  echo "Nextflow runs:"; sed 's/^/  /' times.txt
  ;;

scheduler)
  # Both need the whole of one node, so they run alone.
  base_config
  one_task() { printf "process T { %s }\nworkflow { T() }\n" "$2" > "$1.nf"; }
  # Pending behind a job that holds the node until the deadline passes.
  blocker=$(sbatch --parsable -w nfd-node2 --exclusive -t 10 -o /dev/null --wrap 'sleep 600')
  one_task deadline "time '1 min'; clusterOptions '-w nfd-node2 --deadline=now+150seconds'; script: 'true'"
  nf deadline deadline.nf
  expect "DEADLINE state"   1 "job's deadline" 'slurm: DEADLINE' '!None assigned' -- explain deadline
  scancel "$blocker"
  one_task preempted "clusterOptions '-w nfd-node2 --exclusive --qos=scavenger'; script: 'sleep 300'"
  nf preempted preempted.nf & run=$!
  wait_running nf-T
  urgent=$(sbatch --parsable -w nfd-node2 --exclusive --qos=urgent -t 2 -o /dev/null --wrap 'sleep 30')
  wait $run
  expect "PREEMPTED state"  1 'Preempted by a higher-priority job' 'slurm: PREEMPTED' -- explain preempted
  scancel "$urgent"
  ;;

nodefail-start)
  printf "process.executor='slurm'\nprocess.clusterOptions='-w nfd-node2'\n" > pin.config
  base_config
  nohup timeout 600 nextflow -c base.config -c pin.config -log nodefail.log run main.nf --w sleep </dev/null >nodefail.out 2>&1 &
  until [[ $(squeue -h -t R -n nf-SLEEPER -o %N) == nfd-node2 ]]; do sleep 2; done
  ;;
nodefail-check)
  expect "node failure" 1 'The node failed' 'slurm: NODE_FAIL' -- explain nodefail
  ;;

preflight)
  rm -rf img; mkdir -p img "dir with space" "p%j" ro; chmod 500 ro
  expect "healthy site"           0 'probe ran on nfd-node2' 'work directory .* is writable' '!FAIL' -- preflight -partition main
  expect "too much memory"        1 'scheduler rejects' -- preflight -partition main -mem 900G
  expect "too many CPUs"          1 'scheduler rejects' -- preflight -partition main -cpus 64
  expect "over partition time"    1 'exceeds the partition limit' -- preflight -partition main -time 3:00:00
  expect "garbage input"          1 'Invalid --mem' -- preflight -partition main -mem lots
  expect "QOS limit"              1 'QOSMaxWallDurationPerJobLimit' -- preflight -partition main -qos tiny -time 30
  # A node allocates whole cores, so the QOS limit of 2 CPUs is exceeded with 3.
  expect "partition QOS"          1 'QOSMaxCpuPerJobLimit' -- preflight -partition limited -cpus 3
  expect "unknown account"        1 'scheduler rejects' -- preflight -partition main -account nobody
  expect "known account"          0 'scheduler accepts' -- preflight -partition main -account lab
  expect "every partition"        0 'partition limited' 'partition main' 'partition short' -- preflight
  expect "single-node partition"  0 'only node is this host' -- preflight -partition short
  expect "unknown partition"      1 'could not submit' '!is the work directory shared' -- preflight -partition nope
  expect "spaces in paths"        0 'dir with space is writable' -- nf-doctor preflight -partition main -work "$D/dir with space"
  expect "percent in path"        0 'p%j is writable' -- nf-doctor preflight -partition main -work "$D/p%j"
  expect "work dir not shared"    1 'is the work directory shared' -- nf-doctor preflight -partition main -work "$HOME"
  expect "work dir missing"       2 'cannot write to the work directory' -- nf-doctor preflight -work /nonexistent
  expect "work dir read-only"     2 'cannot write to the work directory' -- nf-doctor preflight -work "$D/ro"
  expect "probe never starts"     2 'was cancelled' 'could not run' -- preflight -partition main -wait 1s
  expect "no probe jobs left"     1 '' -- sh -c 'sleep 3; squeue -h -o %j | grep nfd-probe'

  printf "process.executor='slurm'\napptainer.enabled=true\n" > nextflow.config
  expect "25.10.0 bug, preflight" 1 '#6517' -- preflight -partition main -pipeline images.nf
  nf bug images.nf
  expect "25.10.0 bug, explain"   1 '#6517' -- explain bug
  printf "apptainer.pullTimeout='5 min'\napptainer.cacheDir='%s/img'\n" "$D" >> nextflow.config
  image() { sed -i "s|^params.image = .*|params.image = '$1'|" images.nf; }
  image quay.io/biocontainers/does-not-exist:0.0
  expect "image cannot be pulled" 1 'cannot pull' 'unauthorized' -- preflight -partition main -pipeline images.nf
  nf pull images.nf
  expect "failed pull, explain"   1 'could not pull' -- explain pull
  image alpine:3.20
  expect "image without bash"     1 'no usable /bin/bash' -- preflight -partition main -pipeline images.nf
  image hello-world:latest
  expect "image without shell"    1 'does not run here' -- preflight -partition main -pipeline images.nf
  image alpine:3.20; cp /shared/bash-static . ; cp nextflow.config plain.config
  echo "apptainer.runOptions='-B $D/bash-static:/bin/bash'" >> nextflow.config
  expect "bash bound in"          0 'runs here and has /bin/bash' -- preflight -partition main -pipeline images.nf
  cp plain.config nextflow.config; image ubuntu:24.04
  expect "image pulls and runs"   0 'pulled ubuntu' 'runs here' -- preflight -partition main -pipeline images.nf
  nf good images.nf
  expect "image cached"           0 'already cached' -- preflight -partition main -pipeline images.nf
  expect "cache not writable"     1 'is not writable on this host' -- preflight -partition main -pipeline images.nf -cache "$D/ro"
  expect "unreached image pulled"  1 'cannot pull nfd.invalid/none:1' -- preflight -partition main -pipeline reached.nf
  expect "images reached"         2 'SKIP  1 images, used only by processes the dry run did not reach.*nfd.invalid/none:1' \
                                    'ubuntu-24.04.img runs here' 'stopped before SECOND: what feeds it ran \(FIRST\), but nothing came through filter' \
                                    -- preflight -partition main -pipeline reached.nf -images reached
  ;;

requests)
  # A launch directory of its own: earlier phases leave .nextflow in $D.
  rm -rf req; mkdir req; cp requests.nf req/; cd req || exit 1
  printf "process.executor='slurm'\n" > nextflow.config
  # ESCALATE asks for 60% of a node, then 120% on retry, whatever the node's size.
  printf "escalate_mb: %d\n" $(( $(sinfo -h -p main -o %m | head -1) * 6 / 10 )) > escalate.yml
  expect "requests: refusals"     1 'Slurm refuses HUGE' 'LONGQ.*exceeds the partition limit' 'Slurm refuses ESCALATE on retry 1 \(1 CPU' '!Slurm refuses ESCALATE \(' \
                                    'Slurm refuses BADQOS.*QOSMaxWallDurationPerJobLimit' 'accepts every request of 3 of 7' \
                                    'NOSTUB has no stub' 'not checked: NEEDSFILE' '!Slurm refuses FITS' -- preflight -pipeline requests.nf -partition main -params-file escalate.yml
  leftovers() { shopt -s nullglob dotglob; local f=(* "$D"/.nf-doctor-*); echo "${f[*]}"; }
  expect "requests: no side effects" 0 '^escalate.yml nextflow.config requests.nf$' -- leftovers
  expect "requests: one attempt"  1 '!ESCALATE' -- preflight -pipeline requests.nf -partition main -attempts 1 -params-file escalate.yml
  expect "requests: used partition" 1 'partition main' '!partition short' -- preflight -pipeline requests.nf -params-file escalate.yml
  expect "limits: not set"        1 'resourceLimits is not set' -- preflight -pipeline requests.nf -partition main -params-file escalate.yml
  # Inputs: one on the shared filesystem, one in a home directory only this host has.
  mkdir -p data "$HOME/reads"; echo x > data/a.fq; echo x > "$HOME/reads/b.fq"
  printf "escalate_mb: 10\nreads: '%s/data/*.fq'\n" "$PWD" > shared.yml
  printf "escalate_mb: 10\nreads: '%s/reads/*.fq'\n" "$HOME" > local.yml
  expect "inputs: shared"         1 'staged 1 local input file' 'all 1 input files of the dry run are readable' -- preflight -pipeline requests.nf -partition main -params-file shared.yml
  expect "inputs: not shared"     1 'input /.*/reads/b.fq is not readable on this node' -- preflight -pipeline requests.nf -partition main -params-file local.yml
  printf "process.executor='slurm'\nprocess.resourceLimits=[cpus: 64, memory: '900 GB']\nprofiles { test { params.config_profile_name = 'Test profile' } }\n" > nextflow.config
  expect "limits: above nodes"    1 'resourceLimits allow more than partition main offers' 'a test profile is active' -- preflight -pipeline requests.nf -partition main -profile test -params-file escalate.yml
  printf "process.executor='slurm'\n" > nextflow.config
  echo "input: no-such.csv" > params.yml
  expect "requests: cannot start" 1 'did not start in a dry run: .*no-such.csv' -- preflight -pipeline requests.nf -partition main -params-file params.yml
  printf "process.executor='local'\n" > nextflow.config
  expect "requests: not slurm"    0 'process.executor is "local"' -- preflight -pipeline requests.nf -partition main
  cd "$D" || exit 1
  ;;

examples)
  rm -rf ex-cache ex-work; mkdir -p ex-cache ex-work
  cd examples/failures || exit 1
  example() { rm -rf .nextflow* work; timeout 500 nextflow run main.nf --case "$1" </dev/null >"$1.out" 2>&1; nf-doctor explain; }
  expect "example: memory"   1 'Ran out of memory' -- example memory
  expect "example: command"  1 "not on the task's PATH" -- example command
  expect "example: time"     1 'SIGUSR2' -- example time
  expect "example: retry"    0 'succeeded on retry' -- example retry
  # The onError hook runs explain while Nextflow is still finishing.
  on_error() { rm -rf .nextflow* work nf-doctor.txt; timeout 500 nextflow run main.nf --case command -c ../site/on-error.config >/dev/null 2>&1; cat nf-doctor.txt; }
  expect "example: on error" 0 "not on the task's PATH" 'COMMAND \(job [0-9]+\)' -- on_error
  cd ../site || exit 1
  sed -i "s|/shared/apptainer-cache|$D/ex-cache|" nextflow.config
  printf "process HELLO { container 'ubuntu:24.04'; script: 'echo hello' }\nworkflow { HELLO() }\n" > main.nf
  expect "example: launch"   0 'scheduler accepts' 'HELLO' -- ./launch.sh "$D/ex-work" main.nf
  expect "launch is gated"   1 'is the work directory shared' '!executor >' -- ./launch.sh "$HOME" main.nf
  ;;

joblimits)
  # Run by ../e2e.sh while alice may queue 2 jobs (MaxSubmitJobs=2).
  rm -rf jl; mkdir jl; cp main.nf jl/; cd jl || exit 1
  printf "process.executor='slurm'\n" > nextflow.config
  echo "w: many" > many.yml
  expect "job limits: submit limit" 1 'Slurm takes 2 more queued jobs from you \(MaxSubmitJobs of alice' 'the pipeline has 3 tasks' 'Set executor.queueSize = 2' \
                                      -- preflight -pipeline main.nf -partition main -params-file many.yml
  echo "executor.queueSize = 2" >> nextflow.config
  expect "job limits: queue size"  0 'OK    Slurm takes 2 more queued jobs' -- preflight -pipeline main.nf -partition main -params-file many.yml
  # Both slots taken by held jobs: no queue size helps.
  sbatch --hold -p main --wrap true -o /dev/null >/dev/null; sbatch --hold -p main --wrap true -o /dev/null >/dev/null
  expect "job limits: at the limit" 1 'FAIL  Slurm takes no more queued jobs from you \(MaxSubmitJobs of alice in account lab: 2, 2 in use\)' \
                                      '!queueSize = ' -- preflight -pipeline main.nf -partition main -params-file many.yml
  scancel --me
  cd "$D" || exit 1
  ;;

partitionqos)
  # Run by ../e2e.sh while partition main's QOS pq lets each user queue 1 job.
  cd jl || exit 1
  sbatch --hold -p main --wrap true -o /dev/null >/dev/null
  expect "job limits: partition QOS" 1 'FAIL  Slurm takes no more queued jobs from you \(MaxSubmitJobsPerUser of QOS pq of partition main: 1, 1 in use\)' \
                                       -- preflight -pipeline main.nf -partition main -params-file many.yml
  scancel --me
  cd "$D" || exit 1
  ;;

diagnose)
  # Failures without a failed job, and pipelines that never get one.
  rm -rf dg; mkdir dg; cd dg || exit 1
  one='process T { script: "true" }'
  fault() { # fault NAME SCRIPT [nextflow run args...]
    mkdir "$1"; echo "process.executor='slurm'" > "$1/nextflow.config"; printf '%s\n' "$2" > "$1/main.nf"
    ( cd "$1" && shift 2 && timeout 500 nextflow run main.nf "$@" </dev/null >out.txt 2>&1 )
  }
  explained() { ( cd "$1" && nf-doctor explain ); }
  fault output 'process T { output: path "never.txt"
  script: "true" }
  workflow { T() }'
  fault publish 'process T { publishDir "/proc/nope", mode: "copy", failOnError: true
  output: path "a"
  script: "touch a" }
  workflow { T() }'
  fault denied 'process T { script: "echo x > /proc/version" }
  workflow { T() }'
  fault profile "$one
  workflow { T() }" -profile nope
  fault nofile "$one
  workflow { file('/no/such.fa', checkIfExists: true); T() }"
  fault hook "$one
  workflow { T() }
  workflow.onComplete { throw new RuntimeException('hook') }"
  expect "explain: missing output" 1 'did not write a file' 'Fix: Compare' '!No failed Slurm jobs' -- explained output
  expect "explain: publish"        1 'publish directory' 'Fix: ' '!No failed Slurm jobs' -- explained publish
  expect "explain: task error"     1 'refused access to a file' 'Fix: ' -- explained denied
  expect "explain: unknown profile" 1 'before submitting any job: .*no profile' 'show-profiles' -- explained profile
  expect "explain: missing file"   1 'does not exist on this host' '/no/such.fa' -- explained nofile
  expect "explain: failed hook"    0 'No failed Slurm jobs' -- explained hook

  # Messages first matched as people posted them, here produced.
  echo 'public class Hog { public static void main(String[] a) { var l = new java.util.ArrayList<byte[]>(); while (true) l.add(new byte[1 << 20]); } }' > Hog.java
  javac Hog.java
  fault heap "process T { script: 'java -Xmx32m -cp $PWD Hog' }
  workflow { T() }"
  printf "apptainer.enabled=true\napptainer.pullTimeout='5 min'\napptainer.cacheDir='%s/img'\n" "$D" > apptainer.config
  fault readonly "process T { container 'ubuntu:24.04'; script: 'touch /nfd' }
  workflow { T() }" -c "$PWD/apptainer.config"
  echo "docker.enabled=true" > docker.config
  fault docker "process T { container 'ubuntu:24.04'; script: 'true' }
  workflow { T() }" -c "$PWD/docker.config"
  fault qos "process T { time '30 min'; clusterOptions '--qos=tiny'; script: 'true' }
  workflow { T() }"
  # A server whose certificate no one signed.
  openssl req -x509 -newkey rsa:2048 -nodes -days 1 -keyout key.pem -out cert.pem -subj /CN=localhost -addext subjectAltName=DNS:localhost 2>/dev/null
  python3 -c 'import http.server, ssl
c = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER); c.load_cert_chain("cert.pem", "key.pem")
s = http.server.ThreadingHTTPServer(("localhost", 8443), http.server.SimpleHTTPRequestHandler)
s.socket = c.wrap_socket(s.socket, server_side=True); s.serve_forever()' >server.log 2>&1 & server=$!
  sleep 2
  fault certificate "process T { input: path f
  script: 'true' }
  workflow { T(file('https://localhost:8443/cert.pem')) }"
  echo "includeConfig 'https://localhost:8443/cert.pem'" > include.config
  fault include "$one
  workflow { T() }" -c "$PWD/include.config"
  kill $server
  expect "explain: Java heap"       1 'Java tool ran out of heap' -- explained heap
  expect "explain: read-only"       1 'wrote to a read-only location' -- explained readonly
  expect "explain: no Docker"       1 'task needs Docker' -- explained docker
  expect "explain: over QOS limit"  1 'violates accounting/QOS policy' 'Fix: See your limits' -- explained qos
  expect "explain: certificate"     1 'does not trust' 'trustStore' -- explained certificate
  expect "explain: include, certificate" 1 'Cannot read config file include' 'trustStore' '!syntax error' -- explained include

  # Selectors that match nothing, in the launch directory's configuration.
  fault selectors "process ALIGN { label 'process_low'; script: 'true'; stub: 'true' }
  workflow { ALIGN() }"
  printf "process { withLabel: process_lwo { cpus = 1 }\n withName: 'ALIGNN' { cpus = 1 }\n withLabel: process_low { cpus = 1 } }\n" >> selectors/nextflow.config
  selectors() { ( cd selectors && preflight -partition main -pipeline main.nf ); }
  expect "preflight: selectors"     0 'WARN  withLabel: process_lwo .*Did you mean process_low' 'WARN  withName: ALIGNN .*Did you mean ALIGN' '!withLabel: process_low ' -- selectors

  # A selector of the user's that loses to one of the pipeline's.
  mkdir -p overridden/pipe overridden/run
  printf "process ALIGN { label 'process_low'; script: 'true'; stub: 'true' }\nworkflow { ALIGN() }\n" > overridden/pipe/main.nf
  printf "process.executor='slurm'\nprocess { withName: ALIGN { memory = '100 MB' } }\n" > overridden/pipe/nextflow.config
  echo "process { withLabel: process_low { memory = '200 MB' } }" > overridden/run/mine.config
  overridden() { ( cd overridden/run && preflight -partition main -pipeline ../pipe/main.nf -c mine.config ); }
  expect "preflight: overridden"    0 'WARN  withLabel: process_low sets memory = 200 MB, but ALIGN gets 100 MB' 'FIX   A setting' -- overridden

  # An output Nextflow only warns it did not publish, and an option typed as a parameter.
  mkdir ro; chmod 555 ro
  fault unpublished "process T { publishDir '$PWD/ro', mode: 'copy', failOnError: false
  output: path 'a'
  script: 'touch a' }
  workflow { T() }" --resume
  expect "explain: not published"   1 'could not publish 1 file' 'Note: --resume .*use -resume' -- explained unpublished
  fault crlf 'process T { script: """printf "#!/bin/sh\\r\\n" > s.sh; chmod +x s.sh; ./s.sh""" }
  workflow { T() }'
  expect "explain: line endings"    1 'Windows line endings' 'dos2unix' -- explained crlf

  # Errors from the tools themselves, as bash and Nextflow word them.
  fault notfound 'process T { script: "gghist.R --x" }
  workflow { T() }'
  fault toolong 'process T { script: "/bin/echo \$(seq 1 800000) > /dev/null" }
  workflow { T() }'
  fault openfiles 'process T { script: "ulimit -n 20; for i in \$(seq 40); do exec {fd}</etc/hostname; done" }
  workflow { T() }'
  fault localcpus 'process T { cpus 100000; script: "true" }
  workflow { T() }' -process.executor=local
  fault nullprop 'process T { script:
  def meta = null
  """echo ${meta.id}""" }
  workflow { T() }'
  fault nofunc 'workflow { demo() }'
  expect "explain: not on PATH"     1 "not on the task's PATH" 'bin/ directory' -- explained notfound
  expect "explain: argument list"   1 'too many files' -- explained toolong
  expect "explain: open files"      1 'limit on open files' -- explained openfiles
  expect "explain: local CPUs"      1 'more than the machine Nextflow runs on' -- explained localcpus
  expect "explain: null property"   1 'never set' -- explained nullprop
  expect "explain: no function"     1 'cannot find with those arguments' -- explained nofunc

  # A configuration file beside nextflow.config that nobody passes.
  mkdir unread
  printf "process.executor='slurm'\nprocess.cpus = 1\n" > unread/nextflow.config
  echo "process T { script: 'true'; stub: 'true' }
  workflow { T() }" > unread/main.nf
  echo "process.cpus = 2" > unread/custom.config
  unread() { ( cd unread && preflight -partition main -pipeline main.nf ); }
  expect "preflight: unread config" 0 'WARN  custom.config is in the launch directory' 'FIX   Pass it with -c custom.config' -- unread

  cd profile || exit 1
  expect "preflight: unknown profile" 1 "FAIL  Nextflow cannot load the pipeline: Unknown configuration profile: 'nope'" 'FIX   List them' \
                                        'partition main' -- preflight -partition main -pipeline main.nf -profile nope
  echo "includeConfig ‘x’" > broken.config
  expect "preflight: config syntax" 1 'cannot load the pipeline: Unable to parse config file.*@ line' 'FIX ' -- preflight -partition main -pipeline main.nf -c broken.config
  echo "process.clusterOptions = '--account=nosuch'" > site.config
  expect "preflight: -c is checked" 1 'Slurm refuses T' 'FIX   List yours' -- preflight -partition main -pipeline main.nf -c site.config
  echo "process.time = 4" > units.config
  echo "process.memory = '100 MB'" > more.config
  expect "preflight: no unit"      0 'WARN  process.time = 4 has no unit' -- preflight -partition main -pipeline main.nf -c units.config -c more.config
  cd "$D" || exit 1
  ;;

unavailable)
  expect "no node available"      2 'was cancelled' -- preflight -partition main -wait 20s
  ;;
esac
exit $((fails > 0))
