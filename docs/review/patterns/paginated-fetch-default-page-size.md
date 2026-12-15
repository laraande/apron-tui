# A paginated API fetch keeps the default page size (`gh api --paginate` at GitHub's 30 where 100 is allowed)

- Prevented by: a code-review line: each `--paginate` call sets the largest page size the endpoint takes
- Status: declined 2026-12-14: not pursued (2026-12-14 review)
