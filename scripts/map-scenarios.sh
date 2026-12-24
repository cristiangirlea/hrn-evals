#!/usr/bin/env bash
# Replays the adamap scenarios (docs/mcp-replay.md). Needs Go, adamap and scip-go in PATH.
#   scripts/map-scenarios.sh run [flags] [scenario...]
#   scripts/map-scenarios.sh approve --fingerprint sha256:... --reason "..." scenario
set -euo pipefail
cd "$(dirname "$0")/.."
command=${1:?run or approve}
shift
tool=$(mktemp -d)
trap 'rm -rf "$tool"' EXIT
# Built rather than "go run", which turns every failure into exit status 1.
go build -o "$tool/mcpreplay.exe" ./cmd/mcpreplay
# The index is filed under a made-up commit, so no git history is needed, and Go may download nothing.
"$tool/mcpreplay.exe" "$command" \
  --env GOPROXY=off --env GOTOOLCHAIN=local \
  --setup "adamap index --repo {repo} --commit 0000000000000000000000000000000000000001" \
  fixtures/mcp-replay/map "$@" -- adamap mcp --repo "{repo}"
