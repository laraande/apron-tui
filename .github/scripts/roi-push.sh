#!/usr/bin/env bash
# Puts the days' tooling ROI numbers on the site: copies <dir>/*.json, as
# tools/roi writes them, into data/roi/ of the gh-pages branch and pushes.
# tools/pages-index draws roi.html from them on main's next Pages run.
# `make roi` runs it on the maintainer's machine, where the inputs are.
#
#   roi-push.sh <dir>
#
# Every entry of <dir> must be a regular file named YYYY-MM-DD.json (no
# symlink, no directory) holding one JSON object whose only text is its
# own date and the tool's own keys (the list in `keys` below; a key
# tools/roi adds goes there too, and test_roi_push.py fails until it
# does), with no key twice: the site is public, and the numbers must
# never carry a title, a branch name, a prompt or a path. Anything else
# refuses the whole push. What goes up is jq's own copy of the object,
# never the file's bytes. A day already on the site is replaced; the
# site's other days stay.
#
# It works in a worktree of its own under a temp directory, never in the
# checkout it runs from, on gh-pages as fetched from the remote right then.
# A push that loses a race (the Pages workflow pushing at the same time)
# refetches and tries again. The branch must exist: the Pages workflow
# makes it. The commit is the git user's, as for any commit of theirs.
# Env: ROI_REMOTE (default origin), ROI_BRANCH (default gh-pages).
# Needs jq. bash 3.2 (macOS).
set -euo pipefail

remote=${ROI_REMOTE:-origin}
branch=${ROI_BRANCH:-gh-pages}

if [ $# -ne 1 ]; then
	echo "usage: $0 <dir>" >&2
	exit 2
fi
src=$1
if [ ! -d "$src" ]; then
	echo "$0: '$src' is not a directory" >&2
	exit 1
fi
if ! command -v jq >/dev/null; then
	echo "$0: needs jq, to check the files hold only numbers" >&2
	exit 1
fi
src=$(cd "$src" && pwd)

# The keys tools/roi writes (its Day type), at any depth.
keys='["date","prs","tooling_fix_prs","lines","cost","prompts","sessions","chain",
"product","tooling","docs","product_code","product_test","green","decision"]'

names=()
while IFS= read -r -d '' f; do
	name=${f##*/}
	if ! [[ $name =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}\.json$ ]] || [ -L "$f" ] || [ ! -f "$f" ]; then
		echo "$0: refusing '$f': not a regular file named YYYY-MM-DD.json" >&2
		exit 1
	fi
	day=${name%.json}
	# One object; its only string value is its date and every key is
	# the tool's. jq keeps the last of a key given twice, so a key twice
	# is caught apart: --stream gives every leaf, duplicates included.
	ok=$(jq -s --arg d "$day" --argjson keys "$keys" '
		length == 1 and (.[0] | type == "object" and .date == $d
			and ([.. | strings] == [$d])
			and ([paths | .[] | strings] - $keys == []))' "$f" 2>/dev/null) || ok=false
	if [ "$ok" = true ]; then
		leaves=$(jq -c --stream 'select(length == 2) | .[0]' "$f" | wc -l)
		parsed=$(jq -c 'paths(type != "object" and type != "array" or length == 0)' "$f" | wc -l)
		[ "$leaves" -eq "$parsed" ] || ok=false
	fi
	if [ "$ok" != true ]; then
		echo "$0: refusing '$f': not that day's numbers, or it holds text" >&2
		exit 1
	fi
	names+=("$name")
done < <(find "$src" -mindepth 1 -print0)
if [ ${#names[@]} -eq 0 ]; then
	echo "$0: nothing in '$src' to push" >&2
	exit 1
fi
first=$(printf '%s\n' "${names[@]}" | sort | head -n 1)
last=$(printf '%s\n' "${names[@]}" | sort | tail -n 1)
range="${first%.json}..${last%.json}"

work=$(mktemp -d)
site=$work/site
cleanup() {
	git worktree remove --force "$site" 2>/dev/null || true
	rm -rf "$work"
}
trap cleanup EXIT

for attempt in 1 2 3 4 5; do
	git worktree remove --force "$site" 2>/dev/null || true
	rm -rf "$site"
	# ls-remote exits 2 when the branch is missing; any other failure
	# (network, auth) stops here too.
	found=0
	git ls-remote --exit-code --heads "$remote" "$branch" >/dev/null || found=$?
	if [ "$found" -eq 2 ]; then
		echo "$0: $remote has no $branch branch; the Pages workflow makes it" >&2
		exit 1
	elif [ "$found" -ne 0 ]; then
		echo "$0: cannot read $remote (git ls-remote exited $found)" >&2
		exit 1
	fi
	# A full fetch, not --depth=1 as in CI: a shallow fetch would mark
	# the branch's commit shallow in the maintainer's repository.
	git fetch -q "$remote" "+refs/heads/$branch:refs/remotes/$remote/$branch"
	git worktree add -q --detach "$site" "$remote/$branch"

	mkdir -p "$site/data/roi"
	for name in "${names[@]}"; do
		jq . "$src/$name" >"$site/data/roi/$name"
	done
	git -C "$site" add -- data/roi
	if git -C "$site" diff --cached --quiet; then
		echo "gh-pages data/roi already has these numbers ($range): nothing to push"
		exit 0
	fi
	git -C "$site" commit -q -m "roi data $range"
	if git -C "$site" push -q "$remote" "HEAD:refs/heads/$branch"; then
		echo "gh-pages: roi data $range"
		exit 0
	fi
	echo "push of $branch rejected (attempt $attempt); retrying" >&2
	sleep $((attempt * 2))
done
echo "$0: could not push $branch" >&2
exit 1
