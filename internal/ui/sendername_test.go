package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/laraande/apron-tui/internal/testutil/fakeserver"
	"github.com/laraande/apron-tui/internal/testutil/hostile"
)

// eveWrote runs f on a live session in room a, with mallory and bo its
// members, after a message of eve, recorded as name (as JSON writes it
// between quotes), in room e, which has no member list.
func eveWrote(t *testing.T, name string, f func(t *testing.T, m *Shell, c *fakeserver.Conn, pump func())) {
	t.Helper()
	askFakeserver(t, func(t *testing.T, m *Shell, c *fakeserver.Conn, pump func()) {
		c.Notify("room_update", `{"joined":[{"room_id":"a","title":"a","log_id":"101","latest_log_id":"100","members":[{"user_id":"ada","name":"Ada"},{"user_id":"mallory","name":"Alice"},{"user_id":"bo","name":"Bo"}]},`+
			`{"room_id":"e","title":"e","log_id":"101","latest_log_id":"102","history_log_id":"1"}]}`)
		pump()
		hr := c.Take("history", `{"room_id":"e"}`)
		c.Reply(hr.ID, `{"messages":[{"message_id":"102","log_id":"102","room_id":"e","from":{"user_id":"eve","name":"`+name+`"},"body":{"text":"hi"}}],`+
			`"first_log_id":"102","last_log_id":"102","more":false,"latest_log_id":"102","history_log_id":"1"}`)
		pump()
		f(t, m, c, pump)
	})
}

// N86: a name that only a sender's messages also give gets the user_id in a
// mention, the typing part, /invite and /remove.
func TestN86_SenderMessageNameToldApart(t *testing.T) {
	eveWrote(t, "Alice", func(t *testing.T, m *Shell, c *fakeserver.Conn, pump func()) {
		c.Notify("message", `{"message_id":"103","log_id":"103","room_id":"a","from":{"user_id":"bo","name":"Bo"},"body":{"text":"ask @mallory and @bo now","mentions":["mallory","bo"]}}`)
		pump()
		typingNow(m, typist("mallory", "Alice"))
		shows(t, m, "ask @mallory and @bo now")
		if bar := barText(m, 200); !strings.Contains(bar, "@mallory is typing…") {
			t.Errorf("bar %q", bar)
		}
		for verb, wait := range map[string]string{"/invite": "adding", "/remove": "removing"} {
			runYes(m, verb+" @mallory")
			if got := noteText(m); !strings.HasPrefix(got, wait+" Alice (@mallory) ") {
				t.Errorf("%s: %q", verb, got)
			}
		}
	})
}

// N86: the @ popup of a room lists and finds a sender by their recorded
// name.
func TestN86_PopupFindsSenderByRecordedName(t *testing.T) {
	eveWrote(t, "Zelda", func(t *testing.T, m *Shell, c *fakeserver.Conn, pump func()) {
		m.goTo(roomRef{srv: 0, id: "e"})
		atWordAt(m, "@Zel", -1)
		if ids, _ := personIDs(m); fmt.Sprint(ids) != "[eve]" {
			t.Errorf("rows %v:\n%s", ids, plainScreen(m))
		}
		shows(t, m, "Zelda")
	})
}

// N86, S-M11: a recorded name reaches the @ popup and the text after a
// mention only sanitized.
func TestN86_RecordedNameHostile(t *testing.T) {
	for i, h := range []string{hostile.CSI, hostile.OSC, hostile.Escapes, hostile.C1, hostile.C0, hostile.Bidi, "a\nb\r\nc"} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			eveWrote(t, "MARK"+hostile.JSON(h), func(t *testing.T, m *Shell, c *fakeserver.Conn, pump func()) {
				c.Notify("message", `{"message_id":"103","log_id":"103","room_id":"a","from":{"user_id":"bo","name":"Bo"},"body":{"text":"ask @eve now","mentions":["eve"]}}`)
				pump()
				base := plainScreen(m)
				if !strings.Contains(base, "@eve (MARK") {
					t.Errorf("no name after the mention:\n%s", base)
				}
				hostile.Check(t, "mention", m.View().Content, hostile.Styles(m.View().Content))
				allowed := hostile.Styles(screen(m))
				m.goTo(roomRef{srv: 0, id: "e"})
				atWordAt(m, "@", -1)
				if s := ansi.Strip(screen(m)); !strings.Contains(s, "MARK") {
					t.Errorf("no name in the popup:\n%s", s)
				}
				hostile.Check(t, "popup", screen(m), allowed)
			})
		})
	}
}
