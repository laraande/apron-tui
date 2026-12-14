#!/usr/bin/env bash
# Fetches the whole file list of each pull request that `gh pr list`
# lists cut, for tools/roi's -files. `make roi` runs it.
#
#   roi-files.sh <prs.json> <dir>
#
# <prs.json> is `gh pr list --json ...,changedFiles,files`, which lists at
# most 100 files of a pull request. For each one listing fewer files than
# its changedFiles, it writes <dir>/<number>.json with `gh api --paginate
# repos/{owner}/{repo}/pulls/<number>/files` (GitHub gives at most 3000).
# A fetch that fails (a diff too big for GitHub to list, a network drop)
# leaves no file and is named on stderr: tools/roi then counts gh's 100
# and warns too, and the run goes on. gh runs without GH_TOKEN, so it uses
# the keyring's sign-in. Makes <dir>. Needs python3. bash 3.2 (macOS).
set -euo pipefail

[ $# -eq 2 ] || { echo "usage: roi-files.sh <prs.json> <dir>" >&2; exit 2; }
prs=$1 dir=$2
mkdir -p "$dir"
cut=$(python3 -I -B -c 'import json, sys; [print(int(p["number"])) for p in json.load(open(sys.argv[1])) if int(p.get("changedFiles") or 0) > len(p.get("files") or [])]' "$prs")
for n in $cut; do
	# The file is written only once the whole list is in: a fetch cut off
	# halfway leaves none, rather than half a list.
	if list=$(env -u GH_TOKEN gh api --paginate "repos/{owner}/{repo}/pulls/$n/files?per_page=100"); then
		printf '%s\n' "$list" > "$dir/$n.json"
	else
		echo "roi-files.sh: warning: could not fetch the file list of pull request #$n; it counts on gh pr list's 100" >&2
	fi
done
