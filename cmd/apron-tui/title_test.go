package main

import (
	"testing"

	"github.com/laraande/apron-tui/internal/config"
)

// C12 (slice M3.11a, B4, B7): the title counts only when the file says
// true, whatever notify says, and the Preferences get what it says.
func TestTitleUnreadOption(t *testing.T) {
	off, on := false, true
	for _, tc := range []struct {
		name string
		set  *bool
		want bool
	}{{"unset", nil, false}, {"false", &off, false}, {"true", &on, true}} {
		o := uiOptions(uiEnv{getenv: func(string) string { return "" }}, t.TempDir(),
			config.Config{TitleUnread: tc.set, Notify: []string{}})
		if o.TitleUnread != tc.want || o.Prefs.TitleUnread != tc.set {
			t.Errorf("%s: %v, prefs %v", tc.name, o.TitleUnread, o.Prefs.TitleUnread)
		}
	}
}
