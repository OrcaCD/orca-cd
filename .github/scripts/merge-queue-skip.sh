#!/usr/bin/env bash
# Fails closed (exits 1) unless the merge_group commit is a single PR whose
# current head already passed this workflow for the exact same base and result
# trees. Comparing both trees prevents stale stacked-PR runs from matching.
set -euo pipefail

skip_no() {
  echo "merge-queue-skip: $1" >&2
  exit 1
}

[[ -n "${REF:-}" && -n "${BASE:-}" && -n "${WORKFLOW_FILE:-}" && -n "${REPO:-}" ]] ||
  skip_no "missing required environment variables"

if [[ ! "$REF" =~ ^refs/heads/gh-readonly-queue/.+/pr-([0-9]+)-[0-9a-f]{40}$ ]]; then
  skip_no "ref $REF is not a single-PR merge queue ref"
fi
pr="${BASH_REMATCH[1]}"

base_commit=$(git rev-parse "${BASE}^{commit}" 2>/dev/null || true)
# Multi-PR merge groups stack earlier queued commits ahead of BASE.
if [[ ! "$base_commit" =~ ^[0-9a-f]{40}$ || "$(git rev-parse HEAD^1 2>/dev/null || true)" != "$base_commit" ]]; then
  skip_no "merge group contains multiple commits ahead of base"
fi

base_tree=$(git rev-parse "${base_commit}^{tree}" 2>/dev/null || true)
head_tree=$(git rev-parse "HEAD^{tree}" 2>/dev/null || true)
[[ "$base_tree" =~ ^[0-9a-f]{40}$ && "$head_tree" =~ ^[0-9a-f]{40}$ ]] ||
  skip_no "could not resolve local git trees"

if ! pr_head=$(gh api "repos/${REPO}/pulls/${pr}" --jq '.head.sha' 2>/dev/null); then
  skip_no "could not resolve head SHA for PR #${pr}"
fi
[[ "$pr_head" =~ ^[0-9a-f]{40}$ ]] ||
  skip_no "invalid head SHA for PR #${pr}"

# Match the PR's current head SHA (covered by require_last_push_approval) and
# check only the newest run so an older green run cannot mask a newer failure.
if ! run_json=$(gh api "repos/${REPO}/actions/workflows/${WORKFLOW_FILE}/runs?event=pull_request&head_sha=${pr_head}&per_page=5" 2>/dev/null); then
  skip_no "could not query workflow runs for ${WORKFLOW_FILE}"
fi

IFS=$'\t' read -r run_id run_event run_head run_status run_conclusion < <(
  jq -r '
    (.workflow_runs // []) | sort_by(.id) | last // empty
    | [(.id // "-" | tostring), (.event // "-"), (.head_sha // "-"), (.status // "-"), (.conclusion // "-")]
    | @tsv
  ' <<< "$run_json" 2>/dev/null || true
)

if [[ ! "${run_id:-}" =~ ^[0-9]+$ ]]; then
  skip_no "no pull_request run found for ${WORKFLOW_FILE} on ${pr_head}"
fi
if [[ "$run_event" != "pull_request" || "$run_head" != "$pr_head" ]]; then
  skip_no "latest workflow run metadata does not match PR #${pr}"
fi
if [[ "$run_status" != "completed" || "$run_conclusion" != "success" ]]; then
  skip_no "latest pull_request run ${run_id} is ${run_status}/${run_conclusion}"
fi

tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT

if ! gh run download "$run_id" -n tested-trees -D "$tmp_dir" -R "$REPO" >/dev/null 2>&1; then
  skip_no "tested-trees artifact unavailable for run ${run_id}"
fi

trees_file="${tmp_dir}/tested-trees.txt"
[[ -f "$trees_file" ]] ||
  skip_no "tested-trees.txt missing from artifact"

tested_base=""
tested_head=""
line_count=0
while IFS= read -r line; do
  line_count=$((line_count + 1))
  case "$line" in
    base=*) tested_base="${line#base=}" ;;
    head=*) tested_head="${line#head=}" ;;
    *) skip_no "unexpected line in tested-trees.txt" ;;
  esac
done < "$trees_file"

if [[ "$line_count" -ne 2 || ! "$tested_base" =~ ^[0-9a-f]{40}$ || ! "$tested_head" =~ ^[0-9a-f]{40}$ ]]; then
  skip_no "malformed tested-trees.txt"
fi

if [[ "$tested_base" != "$base_tree" || "$tested_head" != "$head_tree" ]]; then
  skip_no "tested trees (${tested_base:0:8}/${tested_head:0:8}) do not match merge group (${base_tree:0:8}/${head_tree:0:8})"
fi

echo "merge-queue-skip: PR #${pr} run ${run_id} already passed ${WORKFLOW_FILE} for exact trees (${base_tree:0:8}/${head_tree:0:8})" >&2
exit 0
