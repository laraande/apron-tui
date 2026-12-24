package auth

import (
	"testing"

	"github.com/laraande/apron-tui/internal/addr"
	"github.com/laraande/apron-tui/internal/persist"
)

// docs/DESIGN.md §7.7: the folder of a server's account and state is
// servers/<key>, with the key made from the normalized address. A change
// to addr.Normalize, ServerKey, or the names that moves any of these would hide the
// accounts people already have: it needs a migration, and this table
// changes only with one.
func TestServerKeyGolden(t *testing.T) {
	for _, tt := range []struct{ in, norm, key string }{
		{"wss://chat.example/ws", "wss://chat.example/ws", "a13c5c4dc7d71f60"},
		{"wss://Chat.Example:443/ws", "wss://chat.example/ws", "a13c5c4dc7d71f60"},
		{"chat.example/ws", "wss://chat.example/ws", "a13c5c4dc7d71f60"},
		{"wss://chat.example", "wss://chat.example/", "1975a1723577a698"},
		{"wss://chat.example:443", "wss://chat.example/", "1975a1723577a698"},
		{"chat.example", "wss://chat.example/", "1975a1723577a698"},
		{"ws://chat.example/", "ws://chat.example/", "25fe2b0ceaeb6821"},
		{"ws://chat.example:80", "ws://chat.example/", "25fe2b0ceaeb6821"},
		{"wss://chat.example:8443/ws", "wss://chat.example:8443/ws", "c24d88fe030c2bfc"},
		{"WSS://CHAT.EXAMPLE/a/./b/../ws", "wss://chat.example/a/ws", "4e577660a6602463"},
		{"wss://chat.example/%7Euser/%2fws", "wss://chat.example/~user/%2Fws", "2248e9fb005b0292"},
		{"wss://chat.example/ws?room=a b", "wss://chat.example/ws?room=a%20b", "644edcaf8fdccf1a"},
		{"ws://localhost:8080/ws", "ws://localhost:8080/ws", "aa73222fccc35b0c"},
		{"ws://127.0.0.1:8080/", "ws://127.0.0.1:8080/", "f8ccd1c0b47a8396"},
		{"ws://[::1]:8080/ws", "ws://[::1]:8080/ws", "4bafc6d81f60af54"},
		{"wss://b\u00fccher.example/", "wss://xn--bcher-kva.example/", "2730162085bd9c87"},
	} {
		norm, err := addr.Normalize(tt.in)
		if err != nil || norm != tt.norm {
			t.Errorf("Normalize(%q) = %q, %v; want %q", tt.in, norm, err, tt.norm)
			continue
		}
		if dir, want := persist.ServerDir("/state", norm), "/state/servers/"+tt.key; dir != want {
			t.Errorf("ServerDir(%q) = %s; want %s", norm, dir, want)
		}
	}
	if AccountFile != "account.json" {
		t.Errorf("AccountFile = %q", AccountFile)
	}
}
