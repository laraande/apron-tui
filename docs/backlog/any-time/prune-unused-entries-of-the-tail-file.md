# Prune unused entries of the tail file

- **Kind:** enhancement
- **What:** `tail --resume` keeps positions per `user_id` in
  `tail-<name>.json`. An invite token given without `--save` signs in as a
  new identity on every run, so each run adds an entry that is never read
  again (NOTES N68, "Limit"). Nothing resumes wrongly; the file only grows.
- **Proposal:** record when each entry was last used, and drop entries not
  used for 90 days when the file is written. The format change follows
  docs/DESIGN.md §7.7.
- **Why later:** the user chose to keep it a documented limit in M2.1d
  (2026-12-02); it needs a misuse to grow.
- **Done when:** an entry unused for 90 days goes at the next write, with a
  test on a fake clock.
