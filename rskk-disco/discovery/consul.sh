#!/usr/bin/env bash
# Помощен скрипт за стартиране на Consul контейнера
#   discovery/consul.sh - Стартиране и изчакване на Consul da стане достъпен
#   discovery/consul.sh down - убива контейнера
#   discovery/consul.sh logs - показва логовете
set -euo pipefail
cd "$(dirname "$0")"

case ${1:-up} in
  up)
    docker compose -f compose.yml up -d
    printf 'Waiting for Consul'
    until curl -sf http://localhost:8500/v1/status/leader | grep -q ':'; do #изчакваме докато Consul е готов
      printf '.'; sleep 0.5
    done
    echo; echo "Consul ready: http://localhost:8500"
    ;;
  down) docker compose -f compose.yml down ;;
  logs) docker compose -f compose.yml logs -f ;;
  *) echo "usage: $0 [up|down|logs]"; exit 1 ;;
esac
