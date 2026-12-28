# Crash and invariant reports with Sentry (the user decides)

- **Kind:** feature
- **What:** reports of what should never happen, from the people who
  run apron-tui, with the steps that led there. "Usage metrics with
  OpenTelemetry" counts failures; Sentry explains the impossible ones.
- **Proposal:**
  - Soft assertions first: in a release build, a broken invariant is
    reported and the program carries on. Candidates: the segment and
    checkpoint invariants I1–I4 (DESIGN §6, in `store` and `client`),
    a read cursor ahead of the newest record, a gap left after a
    room's recovery ends.
  - Panics: in the Bubble Tea loop, in `ui`'s own goroutines (the
    client run), in `client`'s goroutines (the relay among them, which
    `tail` runs too), and in the planned `vtembed`. Bubble Tea's own
    panic catching keeps only `tea.ErrProgramPanic`, so `ui` runs with
    `tea.WithoutCatchPanics` and its own recover, which restores the
    terminal, then reports.
  - Spec violations by servers: a frame that does not decode, or a
    result the spec does not allow, reported by kind only, tagged with
    server software and protocol version: evidence for NOTES.md's
    *observe* rows.
  - Breadcrumbs (connect, auth, snapshot, history page, room switch,
    reconnect) on each report, each its kind and a relative time only,
    with no ids.
  - After a crash, the event id is printed for the user to put in an
    issue; the item adds an event-id input to the `bug-report` skill.
  - Release tags, so a new issue or a regression is tied to its
    version, with alerts on either.
  - Every report kind is rate-limited in the client (say one per kind
    and server per session), so a bug that fires in a loop, or a
    server that sends bad frames on purpose, sends one report, not
    thousands.
  - Not sent to Sentry: expected failures (no network, a refused
    sign-in, a server down, a rate limit: OpenTelemetry counts them),
    and any content: the server address, room or user ids, message
    text, the hostname, file paths, tokens. `debuglog`'s redaction
    removes only credentials and keeps addresses and text, so it is
    not enough: exception values and breadcrumb messages are fixed
    strings the client chooses (the error's kind, never `err.Error()`
    or a server string, which can hold the address or a server
    notice); `BeforeSend` keeps allow-listed fields and values only;
    `ServerName` is set (never the hostname); and file paths are
    stripped from stack frames, since only CI's cross-build uses
    `-trimpath` (README's and the Makefile's builds don't).
- **To decide:** opt-in or opt-out, as for the metrics; Sentry's hosted
  service (with "Prevent Storing of IP Addresses" on), its open-source
  sponsorship, or a self-hosted Sentry-compatible server; whether a
  report leaving the machine fits `harden` in `cmd/apron-tui`, which
  turns off core dumps (and on Linux, same-user ptrace) because a token
  is in memory during sign-in: a report holds only the stack frames,
  no memory.
- **Done when:** decided with the user; if built, the soft assertions
  above exist, each with a test that it fires and is reported once; a
  panic in `Update` and in a `client` goroutine is reported; a server
  sending bad frames in a loop is reported once; a leak test seeds a
  server address, hostname, home path, message text, room and user ids
  and credentials and finds none in a report; and
  docs/CONFIGURATION.md says what is
  sent and how to turn it off.
