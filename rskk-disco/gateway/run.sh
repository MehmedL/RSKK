#!/usr/bin/env bash
# Пуска единствената инстанция на API gateway на :9080.
# Открива услугите чрез Consul (изисква discovery/consul.sh).
set -euo pipefail
cd "$(dirname "$0")"

go build -o gateway .
exec ./gateway
