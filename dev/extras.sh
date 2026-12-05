#!/usr/bin/env bash
# What the infra playbook does not provide: accounting (for sacct), Java, Nextflow.
set -euo pipefail
NXF=${NXF_VERSION:-25.10.0}
for n in nfd-node1 nfd-node2; do
  docker exec $n sh -c 'apt-get update -qq && apt-get install -y -qq openjdk-21-jre-headless curl >/dev/null'
done
docker exec -i nfd-node1 bash -euo pipefail <<'S'
apt-get install -y -qq mariadb-server slurmdbd >/dev/null
systemctl enable --now mariadb
mysql -e "create database if not exists slurm_acct_db; create user if not exists slurm@localhost identified via unix_socket; grant all on slurm_acct_db.* to slurm@localhost;"
install -o slurm -g slurm -m 600 /dev/stdin /etc/slurm/slurmdbd.conf <<C
AuthType=auth/munge
DbdHost=nfd-node1
SlurmUser=slurm
StorageType=accounting_storage/mysql
StorageUser=slurm
StorageLoc=slurm_acct_db
LogFile=/var/log/slurm/slurmdbd.log
PidFile=/run/slurmdbd.pid
C
systemctl enable slurmdbd; systemctl restart slurmdbd
sleep 5
sacctmgr -i add cluster nfd || true
S
for n in nfd-node1 nfd-node2; do
  docker exec $n sh -c 'sed -i "s|^AccountingStorageType=.*|AccountingStorageType=accounting_storage/slurmdbd\nAccountingStorageHost=nfd-node1|" /etc/slurm/slurm.conf'
done
docker exec nfd-node1 systemctl restart slurmctld
for n in nfd-node1 nfd-node2; do docker exec $n systemctl restart slurmd; done
docker exec nfd-node1 sh -c "curl -fsSL -o /usr/local/bin/nextflow https://github.com/nextflow-io/nextflow/releases/download/v$NXF/nextflow-$NXF-dist && chmod 755 /usr/local/bin/nextflow"
echo "294376ec555695ee0b92e21477600f97c113f2d1ed3fb1f480daf2ee439c4626  /usr/local/bin/nextflow" | docker exec -i nfd-node1 sha256sum -c
docker exec nfd-node1 su - alice -c 'nextflow -version'

# Apptainer on every node. No AppArmor profile is loaded: securityfs is not mounted.
APPTAINER=1.6.0
SHA=b15ef9bc9696a5db81bf270b1758fba6473acae575ebbd66129dc3ca9e578f4b
for n in nfd-node1 nfd-node2; do
  docker exec -i $n bash -euo pipefail <<S
curl -fsSL -o /tmp/a.deb https://github.com/apptainer/apptainer/releases/download/v$APPTAINER/apptainer-suid_${APPTAINER}_amd64.deb
curl -fsSL -o /tmp/b.deb https://github.com/apptainer/apptainer/releases/download/v$APPTAINER/apptainer_${APPTAINER}_amd64.deb
echo "39f4a8f102e1922a90ba13f8b18fb6a0f8cc20958f5c4e51e1926c728fb337be  /tmp/b.deb" | sha256sum -c
echo "$SHA  /tmp/a.deb" | sha256sum -c
apt-get install -y -qq /tmp/b.deb /tmp/a.deb >/dev/null
rm /tmp/a.deb /tmp/b.deb
S
done
