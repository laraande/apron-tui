# /upload refuses every file when the state folder is large, and doesn't say why

- **Kind:** bug
- **What goes wrong:** with more than 10,000 entries under the config and state
  directories, `/upload` refuses any file with `can't tell if <path> is one of
  apron-tui's own files`. It reads as if the file were at fault, and names
  neither the folder nor the limit.
- **Where seen:** 2026-12-30, on a Mac with about 22,600 entries there, nearly
  all from the repo's own tooling. Reproduced with `sendfile.Open`.
- **Severity:** low: it blocks every upload, but apron-tui's own files don't
  normally come near the limit.
- **Fix:** keep refusing, but say why: name the folder, and whether it holds
  too many files or can't be read. Route: `fix-brief`.
