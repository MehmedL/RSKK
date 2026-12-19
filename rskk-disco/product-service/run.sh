#!/usr/bin/env bash
# Пуска 3 инстанции на product-service на свободни портове. Всяка се регистрира
# сама в Consul (изисква discovery/consul.sh). Ctrl+C спира всички.
set -euo pipefail
cd "$(dirname "$0")"

go build -o product-service .
trap 'kill -TERM $(jobs -p) 2>/dev/null; wait' INT TERM EXIT

for i in 1 2 3; do
  PORT=0 INSTANCE_ID=product-service-$i DB_PATH=products.db ./product-service &
done
wait
