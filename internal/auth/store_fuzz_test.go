package auth

import "testing"

// FuzzParseAccount feeds any bytes as account.json: parsing never panics,
// and an account it returns is one to sign in with, for the address asked.
func FuzzParseAccount(f *testing.F) {
	for _, seed := range []string{
		`{"version":1,"address":"wss://chat.example/","scheme":"token","token":"t","user_id":"ada"}`,
		`{"version":1,"address":"wss://chat.example/","scheme":"guest"}`,
		`{"version":1,"address":"wss://other.example/","scheme":"guest"}`,
		`{"version":1,"address":"wss://chat.example/","scheme":"token"}`,
		`{"version":2}`,
		`{"version":2,"address":7}`,
		`{"version":1,"version":1}`,
		`[]`,
		"\xff",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		a, ok, err := parseAccount(b, addr)
		if ok && (err != nil || !a.valid() || a.Address != addr) {
			t.Errorf("parseAccount = %+v, %v, %v", a, ok, err)
		}
	})
}
