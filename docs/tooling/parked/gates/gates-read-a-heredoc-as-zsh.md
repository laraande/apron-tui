# The gates read a heredoc in `$(...)` as zsh ends it, not bash

Hits: 1 (pull request #305's `gh pr create --body "$(cat <<'EOF' ...)"` was
refused as unparsable on 2026-12-14; `--body-file` went through).
