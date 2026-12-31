# fix-upload-large-state-folder: a refused /upload names the folder at fault

Agreed: 2026-12-30 (planner)
Kind: fix

## Symptom

Fixes the docs/BACKLOG.md Bugs entry "/upload refuses every file when the
state folder is large, and doesn't say why".

`/upload` never sends one of apron-tui's own files, which hold the account
token. To tell, `ownFile` (`internal/sendfile/sendfile.go`) lists the config
and state directories, and refuses the file when it can't finish: more than
10,000 entries there (`maxEntries`), or a folder or an entry that can't be
read. Each of these says `can't tell if <path> is one of apron-tui's own
files`, as if the file were at fault. Any other file is refused the same
way, and nothing names the folder or the limit.

Found on 2026-12-30 on a Mac with about 22,600 entries there, nearly all
from the repo's own tooling. Severity low: it blocks every upload, but
apron-tui's own files don't normally come near the limit.

Refusing is right and stays (`docs/briefs/M4.2a1.md`, B4). Only the words
change.

## Reproducing test

`TestOpenSaysWhyItCantTell` (`internal/sendfile/canttell_test.go`) and
`TestUploadSaysWhyNoFileGoes` (`internal/ui/uploadwhy_test.go`) fail at the
brief commit:

```
canttell_test.go:55: ...: can't tell if <dir>/file is one of apron-tui's own files
    want can't send any file: too many files in ~/config (limit 10,000)
uploadwhy_test.go:40: bar "can't tell if a.png is one of apron-tui's own files" / "",
    want "can't send any file: too many files in ~/.local/state/apron-tui (limit 10,000)"
    / "too many in ~/.local/state/apron-tui"
```

The first calls `Open` with real folders. In its first case the config
folder is full and the state folder, listed last, holds the one entry past
the limit: naming the folder being listed at that moment fails it. The
unreadable cases are a folder that can't be listed, one that lists but whose
entries can't be looked at (mode 0400), and a symlink to a target that can't
be reached. They are skipped for root.

The second types `/upload a.png` in a shell over the real opener, and reads
the status bar at 100 and at 44 columns. Its last case has a folder whose
name holds an escape sequence and a bidi override.

## Intended behavior

- **F1** Past the limit the refusal is `can't send any file: too many files
  in <folder> (limit 10,000)`. The limit stays 10,000 for both directories
  together, and the listing still stops at the first entry past it.
  `<folder>` is the config or the state directory, the one under which more
  entries were counted by then, never a folder inside it (planner,
  2026-12-30).
- **F2** Where something there can't be read the refusal is `can't send any
  file: can't read <folder>: <the system's words>`, such as `permission
  denied`. `<folder>` is the folder that can't be opened, listed or looked
  into; for a symlink whose target can't be looked at, the symlink (planner,
  2026-12-30).
- **F3** `<folder>` is the path as apron-tui was given it, with what is under
  it, and the home directory at its start as `~`, as `config init` shows it
  (`tilde`, `cmd/apron-tui/ui.go`): only a whole path part counts, a home
  that ends in `/` works, and an unknown home or `/` shortens nothing
  (planner, 2026-12-30).
- **F4** Where the status bar can't hold the words whole, it says `too many
  in <folder>` or `can't read <folder>`. At 44 columns the bar has 37 cells
  beside the badge: with the default state directory these are 36 and 35, so
  they show whole. A longer path is cut at its end with `…`, as any notice.
  Both forms are sanitized (planner, 2026-12-30).
- **F5** Both refusals still match `ErrCantTell`. A caller that names no
  config or state directory, or an empty one, keeps today's words, `can't
  tell if <path> is one of apron-tui's own files`: there is no folder to
  name. A file found to be one of apron-tui's own before the listing stops
  is still refused as that.

No key, state or order of events changes, so there is no table of states and
inputs.

## Code

- `internal/sendfile/sendfile.go`: the walk's errors carry the folder and
  the reason, and `open` words them (F1, F2, F3, F5). How the UI learns the
  short form is the builder's choice; the package keeps importing only
  `internal/safeopen`.
- `internal/ui/upload.go`: `uploadLooked` sets the short form, as it does for
  `not found` (F4).
- `internal/sendfile/sendfile_test.go`: `TestOpenOwnFilesCannotBeTold` pins
  the old words for the unreadable and the too-many cases. They change to
  the new ones; its "not named" cases, its count of entries and the match
  with `ErrCantTell` stay.
- docs/DESIGN.md: section 8.7, step 1 (where it can't be told), and the
  limits table's row for `sendfile.maxEntries`. docs/GUIDE.md: the list
  under "Nothing is sent, and the line stays, when".
- The entry's file under `docs/backlog/bugs/` is deleted.
- `docs/briefs/M4.2a1.md` keeps the old words: a merged brief is not edited.

- `handcheck/fix-upload-large-state-folder.hc`, new. The runner has no step
  that makes files, but vi, the draft's editor, does (as in `m4.1d2.hc`).
  These steps passed against the old words on 2026-12-30:

  ```text
  key     ctrl+g
  see     "~"
  type    ":!cd $XDG_STATE_HOME/apron-tui && mkdir many && cd many && seq 10001 | xargs touch && echo made\r"
  see     "made"
  type    "\r"
  type    ":q!\r"
  see     "›"
  type    "/upload /etc/shells the shells"
  see-not "looking at"
  key     enter
  ```

  The `see-not` is there for the second it waits: without it the Enter so
  soon after vi was lost. The run's state folder has a long path, so the bar
  shows the short form. The second check removes `many` the same way.

PR #782 (Tab in the path) adds a file to `internal/sendfile` and changes
other lines of `internal/ui/upload.go`. Neither needs the other.

## Checklist

| # | Item | Source | Evidence |
|---|---|---|---|
| C1 | Both reproducing tests fail at the brief commit and pass at HEAD, not weakened | Reproducing test | test TestOpenSaysWhyItCantTell; test TestUploadSaysWhyNoFileGoes |
| C2 | Past the limit the words name the fuller of the two directories and the limit; the listing still stops at entry 10,001 | F1 | test TestOpenSaysWhyItCantTell; test TestOpenOwnFilesCannotBeTold |
| C3 | A folder that can't be listed, one that can't be looked into and a symlink to an unreachable target are each named, with the system's words | F2 | test TestOpenSaysWhyItCantTell |
| C4 | The home directory shows as `~` by whole path parts only; without a home the path is whole | F3 | test TestOpenSaysWhyItCantTell |
| C5 | At 44 columns the status bar shows each short form whole for the default state directory | F4 | golden |
| C6 | A folder name with an escape sequence and a bidi override reaches the bar without them, in both forms | F4 | test TestUploadSaysWhyNoFileGoes |
| C7 | With no directory named, or an empty one, the old words stay; every one of these refusals matches `ErrCantTell`; one of apron-tui's own files is still refused as that | F5 | test TestOpenOwnFilesCannotBeTold; test TestOwnFilesRefused |
| C8 | The guide says both refusals, and what to do: move what isn't apron-tui's out of the folder, or make it readable | F1, F2 | readme |
| C9 | DESIGN 8.7 and the limits table give the new words and name this brief | F1, F2 | design |
| C10 | With 10,001 files in the state folder the bar says `too many in ~/` and the folder, and the line stays; once they are removed the question comes | F1, F4 | hc fix-upload-large-state-folder.hc |

## Out of scope

- The limit itself, and which folders are listed.
- What the repo's tooling keeps in the state folder.

## Stop and ask

- Any other wording on screen, and any change that would let a file through
  that is refused today.
