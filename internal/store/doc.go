// Package store is the in-memory record store of one server: the replay rule
// (§2.3), the four record kinds and their keys (docs/DESIGN.md §4.1), member
// lists (§4.2.2), reaction totals (§4.7), history page validation (§4.3.2,
// N24), and per-room coverage segments with Trim (invariant I1,
// docs/DESIGN.md §4.4).
//
// The store is pure: no I/O, no goroutines, no locks. One session loop owns
// it (docs/DESIGN.md §3). All strings it returns are raw server data; the UI
// passes them through sanitize before drawing.
package store
