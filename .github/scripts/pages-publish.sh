#!/usr/bin/env bash
# Publishes mockup pages to the gh-pages branch, which GitHub Pages serves.
#
#   pages-publish.sh publish <dir> <src>   replace <dir> on gh-pages with
#                                          the files of <src>; an empty or
#                                          missing <src> removes <dir>
#   pages-publish.sh remove <dir>          delete <dir> from gh-pages
#
# <dir> is mockups (main) or pr-preview/pr-<n>/mockups (a pull request).
# Run from a checkout whose remote can push gh-pages. The branch is made on
# the first run. Two runs at once (a merge and a closed PR) both fetch the
# tip and push; the one that loses refetches and tries again.
# Env: PAGES_REMOTE (default origin), PAGES_BRANCH (default gh-pages).
# Indexes (tools/pages-index), each optional:
#   PAGES_INDEX          main's build of the tool: rewrite the site's
#                        index.html from main's docs/PLAN.md, fetched from
#                        branch PAGES_MAIN (default main) in every attempt,
#                        so a retry never pushes an older plan
#   PAGES_PRS_REPO       owner/name: fetch the open pull requests' titles
#                        with gh in every attempt, for the root index
#   PAGES_INDEX_PREVIEW  the pull request's build, and PAGES_PLAN_PREVIEW
#                        its PLAN.md: a preview publish writes the preview's
#                        own index (a pull request's tool never writes the
#                        site's front page)
set -euo pipefail

remote=${PAGES_REMOTE:-origin}
branch=${PAGES_BRANCH:-gh-pages}

usage() {
	echo "usage: $0 publish <dir> <src> | remove <dir>" >&2
	exit 2
}

[ $# -ge 2 ] || usage
cmd=$1 dir=$2
case $cmd in
publish) [ $# -eq 3 ] || usage; src=$3 ;;
remove) [ $# -eq 2 ] || usage ;;
*) usage ;;
esac
# Only fixed shapes: never a path that could reach outside the site or
# replace its root.
if ! [[ $dir =~ ^(mockups|pr-preview/pr-[0-9]+/mockups)$ ]]; then
	echo "$0: refusing directory '$dir'" >&2
	exit 2
fi
if [ "$cmd" = publish ]; then
	if [ ! -d "$src" ] || [ -z "$(ls -A "$src")" ]; then
		echo "nothing in '$src': removing $dir"
		cmd=remove
	else
		# Only files and directories: a symlink could publish a file of
		# the runner.
		odd=$(find "$src" ! -type f ! -type d -print -quit)
		if [ -n "$odd" ]; then
			echo "$0: refusing '$odd': not a regular file" >&2
			exit 1
		fi
		src=$(cd "$src" && pwd)
	fi
fi

work=$(mktemp -d)
site=$work/site
cleanup() {
	git worktree remove --force "$site" 2>/dev/null || true
	git for-each-ref --format='%(refname:short)' "refs/heads/pages-$$-*" | xargs -r -n1 git branch -qD 2>/dev/null || true
	rm -rf "$work"
}
trap cleanup EXIT

for attempt in 1 2 3 4 5; do
	git worktree remove --force "$site" 2>/dev/null || true
	rm -rf "$site"
	orphan="pages-$$-$attempt" # a new name: an earlier attempt's branch may remain
	# ls-remote exits 2 when the branch is missing; any other failure
	# (network, auth) stops here rather than starting a new branch.
	found=0
	git ls-remote --exit-code --heads "$remote" "$branch" >/dev/null || found=$?
	if [ "$found" -eq 0 ]; then
		git fetch -q --depth=1 "$remote" "+refs/heads/$branch:refs/remotes/$remote/$branch"
		git worktree add -q --detach "$site" "$remote/$branch"
	elif [ "$found" -eq 2 ] && [ "$cmd" = remove ]; then
		echo "no $branch branch: nothing to remove"
		exit 0
	elif [ "$found" -ne 2 ]; then
		echo "$0: cannot read $remote (git ls-remote exited $found)" >&2
		exit 1
	else
		git worktree add -q --detach "$site"
		git -C "$site" checkout -q --orphan "$orphan"
		git -C "$site" rm -rqf --ignore-unmatch .
		git -C "$site" clean -qfdx
	fi

	rm -rf "${site:?}/$dir"
	if [ "$cmd" = publish ]; then
		mkdir -p "$site/$dir"
		cp -R "$src/." "$site/$dir/"
	else
		# Drop the emptied pr-preview/pr-<n> directory too.
		parent=$(dirname "$dir")
		[ "$parent" != . ] && rm -rf "${site:?}/$parent"
	fi
	if [ -n "${PAGES_INDEX_PREVIEW:-}" ] && [ "$cmd" = publish ] && [[ $dir =~ ^pr-preview/pr-([0-9]+)/ ]]; then
		"$PAGES_INDEX_PREVIEW" -site "$site" -plan "$PAGES_PLAN_PREVIEW" -preview "${BASH_REMATCH[1]}"
	fi
	if [ -n "${PAGES_INDEX:-}" ]; then
		git fetch -q --depth=1 "$remote" "${PAGES_MAIN:-main}"
		git show FETCH_HEAD:docs/PLAN.md > "$work/plan-main.md"
		prs=()
		if [ -n "${PAGES_PRS_REPO:-}" ]; then
			gh api --paginate "repos/$PAGES_PRS_REPO/pulls?state=open&per_page=100" \
				--jq '.[] | {number, title}' | jq -s . > "$work/prs.json"
			prs=(-prs "$work/prs.json")
		fi
		"$PAGES_INDEX" -site "$site" -plan "$work/plan-main.md" ${prs[@]+"${prs[@]}"} # bash 3.2: an empty array is unset
	fi
	# Serve the files as they are, without a Jekyll build.
	touch "$site/.nojekyll"

	git -C "$site" add -A
	if git -C "$site" diff --cached --quiet; then
		echo "gh-pages already up to date for $dir"
		exit 0
	fi
	git -C "$site" -c user.name="github-actions[bot]" \
		-c user.email="41898282+github-actions[bot]@users.noreply.github.com" \
		commit -q -m "$cmd $dir"
	if git -C "$site" push -q "$remote" "HEAD:refs/heads/$branch"; then
		echo "gh-pages: $cmd $dir"
		exit 0
	fi
	echo "push of gh-pages rejected (attempt $attempt); retrying" >&2
	sleep $((attempt * 2))
done
echo "$0: could not push $branch" >&2
exit 1
