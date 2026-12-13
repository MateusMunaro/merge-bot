#!/usr/bin/env bash
set -euo pipefail

fake="${FAKE_URL:-http://localhost:9090}"
name="${1:?uso: scripts/scenario.sh <cenário> [segundos de espera]}"
wait_seconds="${2:-5}"
file="scenarios/${name}.json"

curl -fsS -X PUT -H 'Content-Type: application/json' --data-binary @"${file}" "${fake}/_admin/scenario"
curl -fsS -X POST "${fake}/_admin/webhooks?event=repo:commit_status_updated"
sleep "${wait_seconds}"
curl -fsS "${fake}/_admin/state"
