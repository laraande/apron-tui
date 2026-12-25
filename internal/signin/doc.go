// Package signin is the sign-in to one server (docs/DESIGN.md §7): the
// scheme question, the page and its pasted or loopback redirect, the token
// prompt, a guest, adding a passkey, and storing the account. login runs it,
// also for the UI, on the plain terminal (Run). cmd/apron-tui keeps the
// flags, the set-up before a sign-in and the UI's adapter, and hands over
// what the flow needs from outside (Env, Options).
//
// It prints only through internal/out, except the OSC 52 copy of the link
// (internal/notify). The terminal's keys are read by KeyReader, which leaves
// no read behind for the UI to lose a key to, unless the terminal's reads
// cannot be stopped (Stoppable).
package signin
