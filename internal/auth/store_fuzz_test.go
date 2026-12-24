package auth

import (
	"testing"

	"github.com/laraande/apron-tui/internal/persist"
)

// FuzzParseAccount feeds any bytes as account.json: parsing never panics,
// and an account it returns is one to sign in with, for the address asked.
func FuzzParseAccount(f *testing.F) {
	for _, seed := range []string{
		`{"version":1,"address":"wss://chat.example/","scheme":"token","token":"t","user_id":"ada"}`,
		`{"version":1,"address":"wss://chat.example/","scheme":"guest"}`,
		`{"version":1,"address":"wss://other.example/","scheme":"guest"}`,
		`{"version":1,"address":"wss://chat.example/","scheme":"token"}`,
		`{"version":1,"address":"wss://chat.example/","scheme":"guest","later":{"x":1}}`,
		`{"version":2}`,
		`{"version":2,"address":7}`,
		`{"version":1,"version":1}`,
		`[]`,
		"\xff",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		a, ok, err := parseAccount(b, testAddr)
		if ok && (err != nil || !a.valid() || a.Address != testAddr) {
			t.Errorf("parseAccount = %+v, %v, %v", a, ok, err)
		}
		if !ok {
			return
		}
		// What loads, saved and loaded again, gives the same account.
		s, sd := newStore(t)
		save(t, s, Account{Scheme: "guest"})
		if err := persist.WritePrivate(accountPath(sd), b); err != nil {
			t.Skip() // not a file the store accepts (size, mode)
		}
		h, err := s.Lock(t.Context(), testAddr)
		if err != nil {
			t.Fatal(err)
		}
		defer h.Unlock()
		if err := h.Save(a); err != nil {
			t.Fatal(err)
		}
		if again, ok, err := h.Load(); err != nil || !ok || again != a {
			t.Errorf("round trip: %+v, %v, %v; want %+v", again, ok, err, a)
		}
	})
}
