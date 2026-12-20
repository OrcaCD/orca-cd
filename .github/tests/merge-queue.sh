#!/usr/bin/env bash
set -euo pipefail

github_dir=$(cd "$(dirname "$0")/.." && pwd)
skip_script="${github_dir}/scripts/merge-queue-skip.sh"

cd "${github_dir}/workflows"
for workflow in ci.yml e2e-tests.yml; do
  yq -e '.on.merge_group.types[] | select(. == "checks_requested")' "$workflow" >/dev/null
  yq -e '.jobs.changes.permissions.actions == "read"' "$workflow" >/dev/null
  yq -e '.jobs.changes.permissions["pull-requests"] == "read"' "$workflow" >/dev/null
  yq -e '.jobs.changes.steps[] | select(.with.name == "tested-trees" and .with.overwrite == true)' "$workflow" >/dev/null
done
yq -e '.on | has("merge_group") | not' codeql.yml >/dev/null
yq -e '(.on | has("pull_request")) and (.on.pull_request == null)' ci.yml >/dev/null
[[ $(yq '.on.push.branches[]' ci.yml) == main ]]
yq -e '.jobs.backend.steps[] | select(.name == "Upload coverage") | .if | test("merge_group")' ci.yml >/dev/null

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
mkdir -p .github/scripts
cp "$skip_script" .github/scripts/merge-queue-skip.sh
chmod +x .github/scripts/merge-queue-skip.sh
git add .github/scripts/merge-queue-skip.sh
git commit -qm base
base=$(git rev-parse HEAD)

# Mock gh CLI so merge-queue-skip.sh is exercised end-to-end without network calls.
mock_bin="$repo/mock-bin"
mock_state="$repo/mock-state"
mkdir -p "$mock_bin" "$mock_state"
cat > "$mock_bin/gh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
state="${MOCK_GH_STATE:?}"
if [[ "${1:-}" == "api" ]]; then
  endpoint="${2:-}"
  case "$endpoint" in
    repos/*/pulls/*)
      [[ -f "$state/pull_fail" ]] && exit 1
      cat "$state/pull_head"
      ;;
    repos/*/actions/workflows/*/runs*)
      [[ -f "$state/runs_fail" ]] && exit 1
      cat "$state/runs.json"
      ;;
    *)
      echo "unexpected gh api endpoint: $endpoint" >&2
      exit 1
      ;;
  esac
elif [[ "${1:-}" == "run" && "${2:-}" == "download" ]]; then
  run_id="${3:-}"
  dir=""
  shift 3
  while [[ $# -gt 0 ]]; do
    case "$1" in
      -D) dir="$2"; shift 2 ;;
      -n|-R) shift 2 ;;
      *) shift ;;
    esac
  done
  [[ -f "$state/artifact-${run_id}.txt" ]] || exit 1
  cp "$state/artifact-${run_id}.txt" "$dir/tested-trees.txt"
else
  echo "unexpected gh invocation: $*" >&2
  exit 1
fi
EOF
chmod +x "$mock_bin/gh"
export PATH="$mock_bin:$PATH"
export MOCK_GH_STATE="$mock_state"
export REPO="OrcaCD/orca-cd"

# The last queued PR alone would skip every test; multi-PR merge groups must not skip.
mkdir backend
touch backend/main.go
git add backend/main.go
git commit -qm backend
backend_commit=$(git rev-parse HEAD)
touch README.md
git add README.md
git commit -qm docs

pr_head="aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
printf '%s\n' "$pr_head" > "$mock_state/pull_head"
cat > "$mock_state/runs.json" <<EOF
{"workflow_runs":[{"id":100,"event":"pull_request","head_sha":"${pr_head}","status":"completed","conclusion":"success"}]}
EOF
printf 'base=%s\nhead=%s\n' "$(git rev-parse "${base}^{tree}")" "$(git rev-parse "HEAD^{tree}")" > "$mock_state/artifact-100.txt"

export EVENT=merge_group BASE="$base" REF="refs/heads/gh-readonly-queue/main/pr-2-${base}" WORKFLOW_FILE=ci.yml GITHUB_OUTPUT="$repo/output"
bash -e -c "$ci"
WORKFLOW_FILE=e2e-tests.yml bash -e -c "$e2e"
diff -u <(printf '%s\n' backend=true frontend=false e2e=true) "$GITHUB_OUTPUT"

# Single-PR merge group whose exact base and result trees already passed skips both workflows.
git reset --hard -q "$backend_commit"
printf 'base=%s\nhead=%s\n' "$(git rev-parse "${base}^{tree}")" "$(git rev-parse "HEAD^{tree}")" > "$mock_state/artifact-100.txt"
: > "$GITHUB_OUTPUT"
WORKFLOW_FILE=ci.yml bash -e -c "$ci"
WORKFLOW_FILE=e2e-tests.yml bash -e -c "$e2e"
diff -u <(printf '%s\n' backend=false frontend=false e2e=false) "$GITHUB_OUTPUT"

# Stacked PR tested against a multi-commit parent still matches after the parent is squashed.
git checkout -q -b parent "$base"
printf 'a\n' > parent-1.txt
git add parent-1.txt
git commit -qm "parent commit 1"
printf 'b\n' > parent-2.txt
git add parent-2.txt
git commit -qm "parent commit 2"
parent_tree=$(git rev-parse "HEAD^{tree}")
git checkout -q -b child
mkdir -p backend
printf 'child\n' > backend/child.go
git add backend/child.go
git commit -qm "child change"
child_tree=$(git rev-parse "HEAD^{tree}")

git checkout -q -b main-squashed "$base"
git merge --squash -q parent
git commit -qm "parent squashed"
squashed_base=$(git rev-parse HEAD)
git merge --squash -q child
git commit -qm "child squashed"

printf 'base=%s\nhead=%s\n' "$parent_tree" "$child_tree" > "$mock_state/artifact-100.txt"
: > "$GITHUB_OUTPUT"
BASE="$squashed_base" REF="refs/heads/gh-readonly-queue/main/pr-3-${squashed_base}" WORKFLOW_FILE=ci.yml bash -e -c "$ci"
BASE="$squashed_base" REF="refs/heads/gh-readonly-queue/main/pr-3-${squashed_base}" WORKFLOW_FILE=e2e-tests.yml bash -e -c "$e2e"
diff -u <(printf '%s\n' backend=false frontend=false e2e=false) "$GITHUB_OUTPUT"

# Mismatched base tree (e.g. retargeted stacked PR) must not skip even if head tree matches.
printf 'base=%s\nhead=%s\n' "$(git rev-parse "${base}^{tree}")" "$child_tree" > "$mock_state/artifact-100.txt"
: > "$GITHUB_OUTPUT"
BASE="$squashed_base" REF="refs/heads/gh-readonly-queue/main/pr-3-${squashed_base}" WORKFLOW_FILE=ci.yml bash -e -c "$ci"
BASE="$squashed_base" REF="refs/heads/gh-readonly-queue/main/pr-3-${squashed_base}" WORKFLOW_FILE=e2e-tests.yml bash -e -c "$e2e"
diff -u <(printf '%s\n' backend=true frontend=false e2e=true) "$GITHUB_OUTPUT"

# Mismatched head tree must not skip.
printf 'base=%s\nhead=%s\n' "$parent_tree" "$(git rev-parse "${base}^{tree}")" > "$mock_state/artifact-100.txt"
: > "$GITHUB_OUTPUT"
BASE="$squashed_base" REF="refs/heads/gh-readonly-queue/main/pr-3-${squashed_base}" WORKFLOW_FILE=ci.yml bash -e -c "$ci"
diff -u <(printf '%s\n' backend=true frontend=false) "$GITHUB_OUTPUT"

# A newer failed run on the same head SHA must prevent skipping despite an older green run.
printf 'base=%s\nhead=%s\n' "$parent_tree" "$child_tree" > "$mock_state/artifact-100.txt"
cat > "$mock_state/runs.json" <<EOF
{"workflow_runs":[
  {"id":100,"event":"pull_request","head_sha":"${pr_head}","status":"completed","conclusion":"success"},
  {"id":101,"event":"pull_request","head_sha":"${pr_head}","status":"completed","conclusion":"failure"}
]}
EOF
: > "$GITHUB_OUTPUT"
BASE="$squashed_base" REF="refs/heads/gh-readonly-queue/main/pr-3-${squashed_base}" WORKFLOW_FILE=ci.yml bash -e -c "$ci"
diff -u <(printf '%s\n' backend=true frontend=false) "$GITHUB_OUTPUT"

# Malformed artifact and API errors must fail closed.
cat > "$mock_state/runs.json" <<EOF
{"workflow_runs":[{"id":100,"event":"pull_request","head_sha":"${pr_head}","status":"completed","conclusion":"success"}]}
EOF
printf 'base=%s\nbase=%s\n' "$parent_tree" "$parent_tree" > "$mock_state/artifact-100.txt"
: > "$GITHUB_OUTPUT"
BASE="$squashed_base" REF="refs/heads/gh-readonly-queue/main/pr-3-${squashed_base}" WORKFLOW_FILE=ci.yml bash -e -c "$ci"
diff -u <(printf '%s\n' backend=true frontend=false) "$GITHUB_OUTPUT"

touch "$mock_state/runs_fail"
: > "$GITHUB_OUTPUT"
BASE="$squashed_base" REF="refs/heads/gh-readonly-queue/main/pr-3-${squashed_base}" WORKFLOW_FILE=ci.yml bash -e -c "$ci"
diff -u <(printf '%s\n' backend=true frontend=false) "$GITHUB_OUTPUT"
rm -f "$mock_state/runs_fail"

# PR path filters, main pushes, and skip-script edits.
git checkout -q -b docs-pr "$base"
touch README.md
git add README.md
git commit -qm docs
EVENT=pull_request BASE=HEAD^1 REF=refs/pull/2/merge GITHUB_OUTPUT=/dev/stdout bash -e -c "$ci" |
  diff -u <(printf '%s\n' backend=false frontend=false) -
EVENT=pull_request BASE=HEAD^1 REF=refs/pull/2/merge GITHUB_OUTPUT=/dev/stdout bash -e -c "$e2e" | grep -qx 'e2e=false'
EVENT=push REF=refs/heads/main GITHUB_OUTPUT=/dev/stdout bash -e -c "$ci" |
  diff -u <(printf '%s\n' backend=true frontend=true) -

printf '# change\n' >> .github/scripts/merge-queue-skip.sh
git add .github/scripts/merge-queue-skip.sh
git commit -qm "edit skip script"
EVENT=pull_request BASE=HEAD^1 REF=refs/pull/4/merge GITHUB_OUTPUT=/dev/stdout bash -e -c "$ci" |
  diff -u <(printf '%s\n' backend=true frontend=true) -
EVENT=pull_request BASE=HEAD^1 REF=refs/pull/4/merge GITHUB_OUTPUT=/dev/stdout bash -e -c "$e2e" | grep -qx 'e2e=true'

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
