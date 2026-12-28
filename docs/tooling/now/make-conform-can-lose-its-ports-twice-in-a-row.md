# `make conform` can lose its ports twice in a row

Another bind takes a port in the first try and in the one retry, so the run
goes red; a rerun passes. Hits: 7 (the runs of fix-debug-quoted-secret,
fix-image-label-mention, M3.11a and fix-address-query-errors; #600, beside
`go test ./...`; #623; #720). Fix sketch: pick the driver's ports below the
range the kernel hands out, or retry more than once. Size: S.
