#!/usr/bin/env bash
docker rm -f nfd-node1 nfd-node2 >/dev/null 2>&1
docker network rm nfd >/dev/null 2>&1
docker volume rm nfd-shared >/dev/null 2>&1
