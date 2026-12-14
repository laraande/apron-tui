# Nits: docs/backlog-telemetry

- 1 fixed [proposal-step-misses-path-it-counts]: the metrics counted panics, which end the process before the exit flush
- 2 fixed [proposal-restates-rule-loosely]: "offline, the data is dropped" assumed the exporter's defaults, whose retry can hold up quitting
- 3 fixed [list-names-rule-reads-complete]: the launch modes and terminal families named some of the set
- 4 fixed [skill-names-doc-section-repo]: the Sentry entry pointed to "the item above" instead of naming it
- 5 fixed [doc-says-new-behavior-works]: "`bug-report` can take one" read as something the skill does today
- 6 fixed [doc-generalizes-over-list-some]: "not sent: usage, timings" while breadcrumbs are a timed trail
- 7 fixed [list-names-rule-reads-complete]: the hardening named the Linux file only, not `harden_other.go`
