// Package proto implements the Apron wire format: the frame envelope (§1,
// §1.1), identifiers (§2), the core frame types (§3), request/response
// matching, and dispatch of notifications by method.
//
// It imports only the standard library (docs/DESIGN.md §2). The transport is
// an interface; the WebSocket implementation lives in internal/client.
//
// Every string decoded here is untrusted server data. Nothing in this package
// displays or logs it: logs carry only methods, request ids, kinds, sizes, and
// reasons, never payloads (which can hold tokens, §3.2.1).
package proto
