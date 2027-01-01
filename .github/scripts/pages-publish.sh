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
# The front pages (tools/pages-index: the journal, the plan, the
# backlog and the list of mockups, among others), each optional:
#   PAGES_INDEX          main's build of the tool: rewrite the site's
#                        index.html, plan.html, tech-tree/index.html,
#                        backlog.html and mockups/index.html,
#                        and journal/ (a page a month, deleted and
#                        written whole each run), from main's docs/PLAN.md
#                        and docs/journal, fetched from branch PAGES_MAIN
#                        (default main) in every attempt, so a retry never
#                        pushes an older plan
#   PAGES_JOURNAL_MAIN   set when main's tool builds the journal (an older
#                        one takes only -prs)
#   PAGES_PRS_REPO       owner/name: fetch the pull requests and workflow
#                        runs with gh, once, and the jobs of failed runs
#                        that the site's data/ci-jobs.json does not have
#                        yet; that file keeps them between runs. The
#                        site's own runs (this workflow, GitHub's Pages
#                        deploy) are left out. A fetch that fails leaves
#                        its part of the journal out, with a warning, and
#                        never stops a publish.
#   PAGES_ZONE           the time zone of the journal's days (default UTC)
#   PAGES_HEALTH         a day's repo health numbers
#                        (.github/scripts/health-measure.sh), kept as the
#                        site's data/health/<date>.json; the day's last
#                        measure replaces an earlier one
#   PAGES_HEALTH_MAIN    set when main's tool draws the health page: it
#                        gets main's docs/health
#   PAGES_BACKLOG_MAIN   set when main's tool draws the backlog page: it
#                        gets main's docs/BACKLOG.md and docs/TOOLING.md
#                        with their entries (docs/backlog, docs/tooling),
#                        and keeps the day's counts in the site's
#                        data/backlog/<date>.json
#   PAGES_CHANGES        a preview publish: the pull request's changes to
#                        docs/mockups (GitHub's pull request files:
#                        filename, status, previous_filename), kept as
#                        pr-preview/pr-<n>/mockup-changes.json for the
#                        site's list of proposed mockups
#   PAGES_INDEX_PREVIEW  the pull request's build, PAGES_PLAN_PREVIEW its
#                        PLAN.md, PAGES_NOTES_PREVIEW its docs/journal,
#                        PAGES_BACKLOG_PREVIEW its docs (for BACKLOG.md,
#                        TOOLING.md and their entries) and
#                        PAGES_REF_PREVIEW its branch (the plan page's
#                        brief links and the backlog page's links;
#                        main when unset):
#                        a preview publish writes the preview's own pages
#                        (a pull request's tool never writes the site's
#                        front pages)
#
# The site's data/ keeps what the pages are drawn from between runs:
# data/health/ (above), data/backlog/ (above), data/ci-jobs.json (above) and data/roi/, the
# tooling ROI numbers that .github/scripts/roi-push.sh pushes from the
# maintainer's machine (`make roi`); main's tool draws roi.html from them.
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
		# The list of mockups (tools/pages-index) is written there.
		if [ -e "$src/index.html" ]; then
			echo "$0: refusing '$src/index.html': the site's list of mockups takes that name" >&2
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

if [ -n "${PAGES_PRS_REPO:-}" ]; then
	if ! gh api --paginate "repos/$PAGES_PRS_REPO/pulls?state=all&per_page=100" \
		--jq '.[] | {number, title, state, draft, fork: (.head.repo.full_name != .base.repo.full_name), created_at, merged_at, body: (.body // "")}' > "$work/prs.lines" ||
		! jq -s . "$work/prs.lines" > "$work/prs.json"; then
		echo "::warning::could not list the pull requests; the journal leaves them out"
		echo '[]' > "$work/prs.json"
	fi
	if ! gh api --paginate "repos/$PAGES_PRS_REPO/actions/runs?per_page=100" \
		--jq '.workflow_runs[] | select(.path != ".github/workflows/pages.yml" and (.path | startswith("dynamic/") | not))
			| {id, run_attempt, name, event, head_branch, pr: (.pull_requests[0].number // 0), status, conclusion, created_at, run_started_at, updated_at}' > "$work/runs.lines" ||
		! jq -s . "$work/runs.lines" > "$work/runs.json"; then
		echo "::warning::could not list the workflow runs; the journal leaves them out"
		echo '[]' > "$work/runs.json"
	fi
	echo '{}' > "$work/jobs.json"
fi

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
		if [ -n "${PAGES_CHANGES:-}" ] && [[ $dir =~ ^pr-preview/pr-[0-9]+/ ]]; then
			cp "$PAGES_CHANGES" "$site/$(dirname "$dir")/mockup-changes.json"
		fi
	else
		# Drop the emptied pr-preview/pr-<n> directory too.
		parent=$(dirname "$dir")
		[ "$parent" != . ] && rm -rf "${site:?}/$parent"
	fi
	if [ -n "${PAGES_HEALTH:-}" ]; then
		day=$(jq -r '.date' "$PAGES_HEALTH") || day=
		if [[ $day =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]]; then
			mkdir -p "$site/data/health"
			cp "$PAGES_HEALTH" "$site/data/health/$day.json"
		else
			echo "::warning::$PAGES_HEALTH has no date; the day's health numbers are left out"
		fi
	fi
	journal=()
	if [ -f "$work/runs.json" ]; then
		# The jobs of failed runs, which tell a failed job from one GitHub
		# cancelled: the site keeps those it has, and only new ones are
		# fetched (jobs.json holds an earlier attempt's).
		cache=$site/data/ci-jobs.json
		mkdir -p "$site/data"
		[ -f "$cache" ] || echo '{}' > "$cache"
		jq -s '.[0] * .[1]' "$cache" "$work/jobs.json" > "$work/known.json"
		mv "$work/known.json" "$work/jobs.json"
		# Keyed by run id and attempt: a re-run keeps its id.
		for key in $(jq -r --slurpfile known "$work/jobs.json" '.[]
			| select(.status == "completed" and (.conclusion | IN("success", "cancelled", "skipped", "neutral") | not))
			| "\(.id)-\(.run_attempt)" | select($known[0][.] == null)' "$work/runs.json"); do
			if ! gh api "repos/$PAGES_PRS_REPO/actions/runs/${key%-*}/attempts/${key##*-}/jobs?per_page=100" \
				--jq '[.jobs[] | {name, conclusion}]' > "$work/run-jobs.json"; then
				echo "::warning::could not fetch the jobs of run $key; trying again next time"
				continue
			fi
			jq --arg k "$key" --slurpfile j "$work/run-jobs.json" '.[$k] = $j[0]' "$work/jobs.json" > "$work/known.json"
			mv "$work/known.json" "$work/jobs.json"
		done
		cp "$work/jobs.json" "$cache"
		journal=(-prs "$work/prs.json" -runs "$work/runs.json" -jobs "$cache" -zone "${PAGES_ZONE:-UTC}")
	fi
	if [ -n "${PAGES_INDEX_PREVIEW:-}" ] && [ "$cmd" = publish ] && [[ $dir =~ ^pr-preview/pr-([0-9]+)/ ]]; then
		notes=()
		[ -n "${PAGES_NOTES_PREVIEW:-}" ] && notes=(-notes "$PAGES_NOTES_PREVIEW")
		[ -n "${PAGES_BACKLOG_PREVIEW:-}" ] &&
			notes+=(-backlog "$PAGES_BACKLOG_PREVIEW/BACKLOG.md" -tooling "$PAGES_BACKLOG_PREVIEW/TOOLING.md")
		[ -n "${PAGES_REF_PREVIEW:-}" ] && notes+=(-ref "$PAGES_REF_PREVIEW")
		"$PAGES_INDEX_PREVIEW" -site "$site" -plan "$PAGES_PLAN_PREVIEW" -preview "${BASH_REMATCH[1]}" \
			${journal[@]+"${journal[@]}"} ${notes[@]+"${notes[@]}"} # bash 3.2: an empty array is unset
	fi
	if [ -n "${PAGES_INDEX:-}" ]; then
		git fetch -q --depth=1 "$remote" "${PAGES_MAIN:-main}"
		git show FETCH_HEAD:docs/PLAN.md > "$work/plan-main.md"
		args=()
		if [ -n "${PAGES_JOURNAL_MAIN:-}" ]; then
			rm -rf "$work/main"
			mkdir "$work/main"
			if git cat-file -e FETCH_HEAD:docs/journal 2>/dev/null; then
				git archive FETCH_HEAD docs/journal | tar -x -C "$work/main"
			fi
			args=(${journal[@]+"${journal[@]}"} -notes "$work/main/docs/journal")
			if [ -n "${PAGES_HEALTH_MAIN:-}" ]; then
				if git cat-file -e FETCH_HEAD:docs/health 2>/dev/null; then
					git archive FETCH_HEAD docs/health | tar -x -C "$work/main"
				fi
				args+=(-health "$work/main/docs/health")
			fi
		elif [ -f "$work/prs.json" ]; then
			args=(-prs "$work/prs.json") # the previews' titles
		fi
		if [ -n "${PAGES_BACKLOG_MAIN:-}" ]; then
			# A file that moved costs its part of the page, not the publish.
			rm -rf "$work/backlogs"
			mkdir "$work/backlogs"
			for f in docs/BACKLOG.md docs/backlog docs/TOOLING.md docs/tooling; do
				if git cat-file -e "FETCH_HEAD:$f" 2>/dev/null; then
					git archive FETCH_HEAD "$f" | tar -x -C "$work/backlogs"
				fi
			done
			if [ -f "$work/backlogs/docs/BACKLOG.md" ]; then
				args+=(-backlog "$work/backlogs/docs/BACKLOG.md")
				if [ -f "$work/backlogs/docs/TOOLING.md" ]; then
					args+=(-tooling "$work/backlogs/docs/TOOLING.md")
				else
					echo "::warning::no docs/TOOLING.md on main: the backlog page has no tooling counts" >&2
				fi
			else
				echo "::warning::no docs/BACKLOG.md on main: no backlog page" >&2
			fi
		fi
		"$PAGES_INDEX" -site "$site" -plan "$work/plan-main.md" ${args[@]+"${args[@]}"}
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
