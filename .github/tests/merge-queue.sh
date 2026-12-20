#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../workflows"
for workflow in ci.yml codeql.yml e2e-tests.yml; do
  yq -e '.on.merge_group.types[] | select(. == "checks_requested")' "$workflow" >/dev/null
done
yq -e '(.on | has("pull_request")) and (.on.pull_request == null)' ci.yml >/dev/null
[[ $(yq '.on.push.branches[]' ci.yml) == main ]]

filter='.jobs.changes.steps[] | select(.id == "filter") | .run'
ci=$(yq -e "$filter" ci.yml)
e2e=$(yq -e "$filter" e2e-tests.yml)
gate=$(yq -e '.jobs.tests.steps[] | select(.id == "gate") | .run' e2e-tests.yml)

repo=$(mktemp -d)
trap 'rm -rf "$repo"' EXIT
cd "$repo"
git init -q
git config user.name Test
git config user.email test@example.org
git commit -qm base --allow-empty
export BASE REF=refs/heads/gh-readonly-queue/main/pr-2 GITHUB_OUTPUT="$repo/output"
BASE=$(git rev-parse HEAD)

# The last queued PR alone would skip every test.
mkdir backend
touch backend/main.go
git add backend/main.go
git commit -qm backend
touch README.md
git add README.md
git commit -qm docs
bash -e -c "$ci"
bash -e -c "$e2e"
diff -u <(printf '%s\n' backend=true frontend=false e2e=true) "$GITHUB_OUTPUT"

BASE=HEAD^1 REF=refs/pull/2/merge GITHUB_OUTPUT=/dev/stdout bash -e -c "$ci" |
  diff -u <(printf '%s\n' backend=false frontend=false) -
BASE=HEAD^1 GITHUB_OUTPUT=/dev/stdout bash -e -c "$e2e" | grep -qx 'e2e=false'
REF=refs/heads/main GITHUB_OUTPUT=/dev/stdout bash -e -c "$ci" |
  diff -u <(printf '%s\n' backend=true frontend=true) -

E2E=false RESULT=skipped bash -e -c "$gate"
E2E=true RESULT=success bash -e -c "$gate"
for filter_result in true ''; do
  for result in skipped failure cancelled; do
    if E2E="$filter_result" RESULT="$result" bash -e -c "$gate" >/dev/null; then
      echo "Required tests accepted $result with e2e=$filter_result" >&2
      exit 1
    fi
  done
done
