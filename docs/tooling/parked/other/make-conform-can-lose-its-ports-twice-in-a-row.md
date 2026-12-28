# `make conform` can lose its ports twice in a row

In the fix-debug-quoted-secret run another bind took a port in the first try
and in the one retry, so the run went red; a rerun passed. In #600 it ran
beside `go test ./...`, whose servers took the ports. In #623 it failed once
with "address already in use" while hand checks and another session's tests
ran; which took the port is not known, and a rerun without the hand checks
passed. In the fix-image-label-mention run it lost both tries in `listener`
mode, and a rerun passed; that run ran nothing beside it, but whether another
session ran tests or a hand check was not noted, so what took the ports is not
known. In the M3.11a run it lost both tries in `paste` mode after `listener`
passed, and a rerun passed; what else ran then was not noted. In the
fix-address-query-errors run it failed in `paste` mode; in the rerun
`listener` lost its first try and the retry passed, and so did `paste`; what
else ran on the machine was not noted. In #720 it lost both tries in `paste`
mode again; another session's `go test -race ./...` was running minutes later,
and a rerun once that had ended passed (hits: 7). Parked: the rule never to
run it beside `go test ./...` (docs/CONFORMANCE.md) covers the second;
un-parks on a hit with no other test or hand check running.
