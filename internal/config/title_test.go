package config

import (
	"path/filepath"
	"strings"
	"testing"
)

// C12 (slice M3.11a, B7): title_unread loads unset, true and false, a wrong
// type is an error naming it, and the starter file has it after
// notify_about.
func TestLoadTitleUnread(t *testing.T) {
	for _, tc := range []struct{ file, want, err string }{
		{"", "unset", ""},
		{"title_unread = true\n", "true", ""},
		{"title_unread = false\n", "false", ""},
		{"title_unread = \"yes\"\n", "", "title_unread must be true or false"},
		{"title_unread = 1\n", "", "title_unread must be true or false"},
	} {
		dir := cfgDir(t)
		write(t, filepath.Join(dir, ConfigFile), tc.file, 0o600)
		c, err := LoadSettings(dir)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%q: %v, want %q", tc.file, err, tc.err)
			}
			continue
		}
		got := "unset"
		if c.TitleUnread != nil {
			got = map[bool]string{true: "true", false: "false"}[*c.TitleUnread]
		}
		if err != nil || got != tc.want || len(c.Unknown) > 0 {
			t.Errorf("%q: %s, unknown %v, %v; want %s", tc.file, got, c.Unknown, err, tc.want)
		}
	}
	tmpl := string(Template("dev"))
	about, title := strings.Index(tmpl, "\n# notify_about = "), strings.Index(tmpl, "\n# title_unread = false\n")
	if about < 0 || title < about || strings.Contains(tmpl[about+1:title], "\n# away_after") {
		t.Errorf("title_unread is not after notify_about:\n%s", tmpl)
	}
}
