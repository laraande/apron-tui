package ui

import "testing"

// C1, C3 (M3.1b1 B1, B2): each local command is found by its first word
// and reaches its row's run; a first word no row runs gets the `not
// sent` warning and the draft is kept.
func TestCommandTableRuns(t *testing.T) {
	for _, c := range []struct {
		word string
		act  action
	}{
		{"/read", actMarkRead}, {"/set", actSetReturn}, {"/mouse", actMouse},
		{"/reconnect", actReconnect}, {"/add-server", actAddServer},
	} {
		r := commandRow(c.word)
		if r == nil || r.act != c.act || r.run == nil {
			t.Errorf("%s: row %+v", c.word, r)
		}
	}
	for _, w := range []string{"/topic", "/keys", "/quit", "/mute", "/nick", "/readx", "/"} {
		if commandRow(w) != nil {
			t.Errorf("%s has a row that runs", w)
		}
		m, s := outShell(Options{}, 100, 30)
		keys(m, typed(w)...)
		keys(m, "enter")
		if m.notice == nil || m.notice.text.String() != w+" not sent: commands come with M3 (// sends it)" || string(m.draft) != w || len(s.posts) != 0 {
			t.Errorf("%s: notice %+v, draft %q", w, m.notice, string(m.draft))
		}
	}
}
