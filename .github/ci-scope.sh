#!/usr/bin/env bash
# Has this CI job already passed on exactly these inputs?
#
#   ci-scope.sh <job> <path>...
#
#   <job>   short job key: "api" or "web"
#   <path>  every file or directory, relative to the repository root, whose content can
#           change the job's result. A job that starts reading a file outside these paths
#           must add it here, or a change to that file alone would not re-run the job.
#
# Fingerprint: the blobs under <path> at HEAD (mode, hash and path of each), with Markdown
# left out as in the workflow's paths-ignore. When a job runs its checks and passes, it
# uploads an artifact named verified-<job>-<fingerprint>. This script looks that name up
# across the repository's artifacts, PR runs included:
# - a PR run tests the merge commit, and the squash merge puts that same tree on master,
#   so the push run finds the PR's artifact and does not test the code again;
# - a PR that changes only the Go side has the web inputs of master, already verified there,
#   and the other way round.
# An artifact lives for the retention the job gives it (14 days), so a result is never
# reused for longer than that: unchanged code is checked again against a newer runner image
# and toolchain at least that often.
#
# Fails safe: an API error, an unknown fingerprint or a requested full run (CI_FULL=true)
# all give verified=false, and the job runs everything.
#
# Outputs (GITHUB_OUTPUT): fp, verified, marker (artifact name), marker-file (its content).
set -uo pipefail

job="${1:?job key required}"
shift
[ "$#" -gt 0 ] || { echo "::error::ci-scope.sh: no input paths for $job"; exit 1; }

cd "$(git rev-parse --show-toplevel)" || exit 1

out="${GITHUB_OUTPUT:-/dev/stdout}"
tmp="${RUNNER_TEMP:-${TMPDIR:-/tmp}}"

# ls-tree prints "<mode> blob <hash>\t<path>" per file; a missing path prints nothing, so
# deleting an input changes the fingerprint too.
listing=$(git ls-tree -r --full-tree HEAD -- "$@") || {
  echo "::warning title=CI scope::git ls-tree failed; running every check."
  echo "verified=false" >>"$out"
  exit 0
}
fp=$( { echo "$job"; printf '%s\n' "$listing" | grep -v '\.md$'; } | sha256sum | cut -d' ' -f1)
marker="verified-$job-$fp"

mkdir -p "$tmp/ci-scope"
marker_file="$tmp/ci-scope/$marker.txt"
printf 'job=%s\nfp=%s\nsha=%s\nevent=%s\nref=%s\nrun=%s\n' \
  "$job" "$fp" "$(git rev-parse HEAD)" "${GITHUB_EVENT_NAME:-}" "${GITHUB_REF:-}" "${GITHUB_RUN_ID:-}" >"$marker_file"

{
  echo "fp=$fp"
  echo "marker=$marker"
  echo "marker-file=$marker_file"
} >>"$out"

verified=false
if [ "${CI_FULL:-}" = "true" ]; then
  echo "Full run requested: earlier results are not used."
elif [ -z "${GITHUB_REPOSITORY:-}" ]; then
  echo "GITHUB_REPOSITORY is not set; running every check."
else
  # Only artifacts of this repository's own branches count (not a fork's PR run), and only
  # live ones: an expired artifact still shows up in the list.
  found=$(gh api "repos/$GITHUB_REPOSITORY/actions/artifacts?name=$marker&per_page=20" --jq "
    [.artifacts[]
      | select(.name == \"$marker\" and (.expired | not)
               and .workflow_run.head_repository_id == .workflow_run.repository_id)]
    | first // empty
    | \"\(.workflow_run.id) \(.workflow_run.head_branch)\"" 2>&1)
  status=$?
  if [ "$status" -ne 0 ]; then
    echo "::warning title=CI scope::Could not look up earlier results ($(printf '%s' "$found" | head -c 200)); running every check."
  elif [ -n "$found" ]; then
    verified=true
    read -r run_id branch <<<"$found"
    # No ':' or ',' in the title: they separate workflow-command properties.
    echo "::notice title=$job already passed::The same $job inputs passed in run $run_id ($branch); checks skipped. Fingerprint ${fp:0:12}."
  else
    echo "No earlier pass for $job with fingerprint ${fp:0:12}; running every check."
  fi
fi

echo "verified=$verified" >>"$out"
