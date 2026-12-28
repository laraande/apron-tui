# Usage metrics with OpenTelemetry (the user decides)

- **Kind:** feature
- **What:** counts and timings from the people who run apron-tui, so
  the maintainer sees how it is used and how often things fail. The
  client sends OpenTelemetry metrics (the `otlpmetrichttp` exporter,
  cgo-free) over https to a Collector the maintainer runs, which
  forwards them to a backend. No backend key ships in the binary.
- **Proposal:**
  - Counters: launches by subcommand (each one `main.go` has),
    commands used, reconnects by reason, errors by kind (decode, auth,
    history). Histograms: connect, auth and history-page time, session
    length, rooms per account (bucketed). Panics are left to "Crash
    and invariant reports with Sentry": a panic ends the process
    before any flush.
  - Every value is from a fixed set in the client: a command is
    counted by its name in the command table, and anything else
    (a mistyped `/...` line is user text) as `unknown`.
  - Attributes on every metric: version, OS, arch, terminal family
    (each terminal docs/TERMINALS.md lists, and other), protocol
    version, server software family. Never sent: the server address,
    room or user ids, message text, the hostname, file paths.
  - Delta temporality (many short processes). On exit, `Shutdown`
    gets a context of a second or two and the exporter's retry is off
    or short, so an unreachable Collector never holds up quitting;
    the data is then dropped.
  - A new `internal/telemetry` *(planned)* package, a no-op by
    default; `client` and `ui` emit through a small interface. DESIGN
    §2's import rules and archtest gain a line for it.
  - The Collector rate-limits, keeps only allow-listed attributes and
    values, and drops the sender's IP address: an open-source client
    holds no secret, so anyone can post to it.
- **To decide:** opt-in (a first-run question or a config key) or
  opt-out with a notice; whether a random install id in the state
  folder is sent, to count people and not only launches; the backend
  behind the Collector, hosted or self-hosted, and its cost.
- **Done when:** decided with the user; if built,
  docs/CONFIGURATION.md says what is
  sent and how to turn it off, a test shows nothing is sent when it is
  off, a test checks each metric's attribute keys and values against
  the allow-list, and a test shows quitting with an unreachable
  Collector returns within the bound.
