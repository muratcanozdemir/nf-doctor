#!/usr/bin/env bash
# Every failure mode on a real cluster. Run after dev/up.sh and dev/extras.sh.
# Single quotes are expanded on the cluster; functions are passed to expect.
# shellcheck disable=SC2016
# The node failure test waits for Slurm to give up on a node.
set -euo pipefail
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT=$(dirname "$HERE")
HEAD=nfd-node1
fails=0

phase() { docker exec $HEAD su - alice -c "bash /shared/alice/e2e/cluster.sh $1" || fails=1; }
root() { docker exec $HEAD "$@"; }

(cd "$ROOT" && CGO_ENABLED=0 go build -trimpath -o .work/nf-doctor ./cmd/nf-doctor)
docker cp "$ROOT/.work/nf-doctor" $HEAD:/usr/local/bin/

echo "==> cluster setup: short node timeout, preemption, QOS, accounts, extra partitions"
for n in nfd-node1 nfd-node2; do
  docker exec $n sh -c 'grep -q "^SlurmdTimeout=30" /etc/slurm/slurm.conf || cat >> /etc/slurm/slurm.conf <<C
SlurmdTimeout=30
AccountingStorageEnforce=associations,limits,qos
PartitionName=short Nodes=nfd-node1 MaxTime=00:10:00 State=UP
PartitionName=limited Nodes=ALL MaxTime=01:00:00 QOS=tiny State=UP
C'
  docker exec $n sh -c 'grep -q "^PreemptType" /etc/slurm/slurm.conf || printf "PreemptType=preempt/qos\nPreemptMode=CANCEL\n" >> /etc/slurm/slurm.conf'
  # A Docker client with no daemon, as a task that asks for Docker finds a node.
  docker exec $n sh -c 'command -v docker >/dev/null || apt-get install -y -qq docker.io >/dev/null
systemctl disable --now docker.socket docker containerd >/dev/null 2>&1; rm -f /var/run/docker.sock'
done
root sh -c 'command -v javac >/dev/null || apt-get install -y -qq openjdk-21-jdk-headless >/dev/null'
root sh -c 'sacctmgr -i add qos tiny set MaxWall=5 MaxTRESPerJob=cpu=2 Flags=DenyOnLimit
sacctmgr -i add account lab
sacctmgr -i add user alice account=lab defaultqos=normal
sacctmgr -i add qos scavenger
sacctmgr -i add qos urgent
sacctmgr -i modify qos urgent set preempt=scavenger
sacctmgr -i modify user alice set qos=normal,tiny,scavenger,urgent' >/dev/null || true
root systemctl restart slurmctld
for n in nfd-node1 nfd-node2; do docker exec $n systemctl restart slurmd; done
root sh -c 'until [ "$(sinfo -h -p main -t idle -o %D)" = 2 ]; do sleep 2; done'
docker exec $HEAD sh -c 'command -v bash-static >/dev/null || apt-get install -y -qq bash-static >/dev/null; cp /usr/bin/bash-static /shared/bash-static'
root su - alice -c 'rm -rf /shared/alice/e2e; mkdir -p /shared/alice/e2e'
for f in main.nf images.nf reached.nf requests.nf cluster.sh; do
  docker exec -i $HEAD su - alice -c "cat > /shared/alice/e2e/$f" < "$HERE/e2e/$f"
done

echo "==> explain: task failures"; phase tasks
# An admin sees every user's jobs.
# Captured first: with pipefail, grep -q leaving early would fail the pipe (SIGPIPE).
site=$(root nf-doctor usage -site -since now-1days 2>&1) || true
if grep -qE '^alice +MANY' <<<"$site"; then echo "ok    usage: site, as root"
else echo "FAIL  usage: site, as root"; echo "$site"; fails=1; fi
echo "==> explain: node failure"
phase nodefail-start
docker pause nfd-node2 >/dev/null
trap 'docker unpause nfd-node2 >/dev/null 2>&1 || true' EXIT
root sh -c 'until sacct -X -n -P --name=nf-SLEEPER -o State | tail -1 | grep -q NODE_FAIL; do sleep 5; done'
docker unpause nfd-node2 >/dev/null
root su - alice -c 'until grep -q "Goodbye" /shared/alice/e2e/nodefail.log; do sleep 5; done'
phase nodefail-check
root sh -c 'until [ "$(sinfo -h -p main -t idle -o %D)" = 2 ]; do sleep 2; done'

echo "==> explain: preemption and deadlines"; phase scheduler
echo "==> preflight"; phase preflight
echo "==> preflight: process requests"; phase requests
echo "==> preflight: job limits"
root sacctmgr -i modify user alice set MaxSubmitJobs=2 >/dev/null
phase joblimits
root sacctmgr -i modify user alice set MaxSubmitJobs=-1 >/dev/null
echo "==> preflight: partition QOS"
root sacctmgr -i add qos pq MaxSubmitJobsPerUser=1 >/dev/null
root scontrol update PartitionName=main QOS=pq
phase partitionqos
root scontrol update PartitionName=main QOS=
root sacctmgr -i delete qos pq >/dev/null
echo "==> failures without a failed job, and config errors"; phase diagnose
echo "==> examples"
tar -C "$ROOT" -c examples | docker exec -i $HEAD su - alice -c 'tar -C /shared/alice/e2e -x'
phase examples
echo "==> preflight: partition down"
root scontrol update partitionname=main state=down
phase unavailable
root scontrol update partitionname=main state=up

if [[ $fails == 0 ]]; then echo PASSED; else echo FAILED; exit 1; fi
