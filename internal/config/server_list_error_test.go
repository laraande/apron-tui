package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A change of the server list (login, tail --save, logout) that meets a
// broken servers.toml says so without quoting it.
func TestUpdateServersDoesNotQuoteFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ServersFile)
	if err := os.WriteFile(path, []byte(`"wss://h.example/?key=QUERYSECRET" = 1`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := UpdateServers(dir, func(l []Server) ([]Server, bool) { return l, true })
	if err == nil {
		t.Fatal("no error")
	}
	if got := err.Error(); !strings.HasPrefix(got, path+" is not a valid server list: it holds an unknown key") || strings.Contains(got, "SECRET") {
		t.Errorf("error %q", got)
	}
}

// Load and a change of the list say the same of a servers.toml that does not
// parse, or holds an unknown key or a value of the wrong type, and none of
// it quotes the file (brief F1).
func TestServerListErrorWords(t *testing.T) {
	const want = "; each server is a [[server]] table with an address"
	for _, tc := range []struct{ name, toml, msg string }{
		{"syntax", "[[server]]\naddress = QUERYSECRET\n", " is not a valid server list (line 2)"},
		{"unknown key", "QUERYSECRET = 1\n", " is not a valid server list: it holds an unknown key" + want},
		{"wrong type", "[server]\naddress = \"QUERYSECRET\"\n", " is not a valid server list: it holds a value of the wrong type" + want},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := cfgDir(t)
			path := filepath.Join(dir, ServersFile)
			write(t, path, tc.toml, 0o600)
			_, loadErr := Load(dir)
			_, listErr := LoadServers(dir)
			updateErr := UpdateServers(dir, func(l []Server) ([]Server, bool) { return l, true })
			for from, err := range map[string]error{"Load": loadErr, "LoadServers": listErr, "UpdateServers": updateErr, "Recheck": Recheck(dir, Config{}).Err} {
				if err == nil || err.Error() != path+tc.msg {
					t.Errorf("%s: %v; want %q", from, err, path+tc.msg)
				}
			}
		})
	}
}

// A config.toml that does not parse keeps the parser's words (brief F2).
func TestSettingsErrorKeepsParserWords(t *testing.T) {
	dir := cfgDir(t)
	path := filepath.Join(dir, ConfigFile)
	write(t, path, "ascii = nope\n", 0o600)
	_, err := Load(dir)
	if err == nil || !strings.HasPrefix(err.Error(), path+": toml: ") || !strings.Contains(err.Error(), "nope") {
		t.Errorf("error %v", err)
	}
}
