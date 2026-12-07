#!/usr/bin/env bash
# Two systemd containers running Slurm, with a shared /shared volume.
# NFD_NODE_CPUS and NFD_NODE_MEMORY size each node container (docker run --cpus,
# --memory); UBUNTU_MIRROR overrides the node image's Ubuntu mirror.
set -euo pipefail
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT=$(dirname "$HERE")
INFRA=${SLURM_INFRA:-$HOME/mlops-demo/infra/slurm}
WORK=$ROOT/.work
mkdir -p "$WORK"
[[ -f $WORK/id_ed25519 ]] || ssh-keygen -q -t ed25519 -N '' -f "$WORK/id_ed25519"
build_args=()
[[ -n ${UBUNTU_MIRROR:-} ]] && build_args=(--build-arg "UBUNTU_MIRROR=$UBUNTU_MIRROR")
docker build -q -t nfd-node "${build_args[@]}" -f "$INFRA/test/Dockerfile.node" "$INFRA/test" >/dev/null
docker network inspect nfd >/dev/null 2>&1 || docker network create nfd >/dev/null
for i in 1 2; do
  n=nfd-node$i
  docker rm -f $n >/dev/null 2>&1 || true
  docker run -d --name $n --hostname $n --network nfd --cpus "${NFD_NODE_CPUS:-2}" --memory "${NFD_NODE_MEMORY:-1500m}" \
    --privileged --cgroupns=private --tmpfs /tmp:exec,mode=1777 --tmpfs /run --tmpfs /run/lock \
    -v nfd-shared:/shared -p "127.0.0.1:221$i:22" nfd-node >/dev/null
  docker cp "$WORK/id_ed25519.pub" $n:/home/ansible/.ssh/authorized_keys
  docker exec $n sh -c 'chown ansible:ansible /home/ansible/.ssh/authorized_keys; chmod 1777 /shared'
  until ssh -q -i "$WORK/id_ed25519" -p 221$i -o StrictHostKeyChecking=no \
    -o UserKnownHostsFile=/dev/null -o ConnectTimeout=2 ansible@127.0.0.1 true; do sleep 1; done
done
ANSIBLE_ROLES_PATH="$INFRA/roles" uvx --python 3.13 --with-requirements "$HERE/requirements.txt" --from ansible-core \
  ansible-playbook -i "$HERE/inventory.yml" "$HERE/site.yml" \
    -e @"$INFRA/group_vars/all.yml" -e @"$HERE/vars.yml"
docker exec nfd-node1 su - alice -c 'sinfo -N -l'
