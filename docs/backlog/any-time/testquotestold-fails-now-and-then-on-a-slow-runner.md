# `TestQuotesTold` fails now and then on a slow runner

- **Kind:** chore
- **What:** the test (`internal/client/quotes_test.go`) names no messages,
  then names one again at once, and expects a single result. When the client
  handles the two calls apart, an empty result comes first and the test
  fails. Seen once, on arm64 CI in #729; 120 local runs passed. The cause is
  read from the test, not reproduced.
- **Proposal:** wait for the empty result before naming the message again.
- **Why later:** small, and seen once; until then, rerun a pull request's
  CI that fails on it.
- **Done when:** the test passes however the two calls are handled.
