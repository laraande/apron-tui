package signin

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/persist"
	"github.com/laraande/apron-tui/internal/proto"
)

// Small copies of cmd/apron-tui's test helpers: most sign-in tests are
// there, since they start from login's flags (login_test.go,
// schemes_test.go).

// syncBuf is a bytes.Buffer safe for the sign-in's goroutine and the test.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// waitFor polls until buf holds sub.
func waitFor(t *testing.T, buf *syncBuf, sub string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(buf.String(), sub) {
		if time.Now().After(deadline) {
			t.Fatalf("output lacks %q:\n%s", sub, buf.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// pipeTerm is a terminal over the read end of a pipe: a file, so its reads
// can be stopped, as on stdin.
func pipeTerm(t *testing.T) (StdTerminal, *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close(); w.Close() })
	return StdTerminal{r}, w
}

// readNext reads what is in r now, with a time limit.
func readNext(t *testing.T, r *os.File) string {
	t.Helper()
	if err := r.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.SetReadDeadline(time.Time{}) }() // reset; the pipe may be closed by now
	buf := make([]byte, 64)
	n, err := r.Read(buf)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(buf[:n])
}

// mustWrite writes s to w, failing the test if it cannot. Call it from the
// test goroutine only.
func mustWrite(t *testing.T, w io.Writer, s string) {
	t.Helper()
	if _, err := io.WriteString(w, s); err != nil {
		t.Fatal(err)
	}
}

// storeAccount stores a for addr under a new state dir and returns the
// dir and the account file's path.
func storeAccount(t *testing.T, addr string, a auth.Account) (string, string) {
	t.Helper()
	sd := filepath.Join(t.TempDir(), "state")
	h, err := auth.NewStore(sd).Lock(t.Context(), addr)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Unlock()
	if err := h.Save(a); err != nil {
		t.Fatal(err)
	}
	return sd, filepath.Join(persist.ServerDir(sd, addr), auth.AccountFile)
}

func storedAccount(t *testing.T, stateDir, addr string) (auth.Account, bool) {
	t.Helper()
	a, ok, err := auth.NewStore(stateDir).Load(addr)
	if err != nil {
		t.Fatal(err)
	}
	return a, ok
}

// unreadableCases are the ways an account file does not read that
// --replace, or a yes, writes over (unreadableAccount, below).
var unreadableCases = []string{"invalid", "mode", "large", "symlink"}

// unreadableAccount breaks the account file at path in the way named:
// "invalid" (not an account file), "mode" (0644), "large" (over the
// size limit), or "symlink" (a link to a
// good file elsewhere, which it returns). The file was a good one of bob's.
func unreadableAccount(t *testing.T, path, how string) (target string) {
	t.Helper()
	switch how {
	case "invalid":
		if err := persist.WritePrivate(path, []byte(`{"version":1,"scheme":"tok`)); err != nil {
			t.Fatal(err)
		}
	case "mode":
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
	case "large":
		if err := persist.WritePrivate(path, bytes.Repeat([]byte(" "), 65<<10)); err != nil {
			t.Fatal(err)
		}
	case "symlink":
		target = filepath.Join(t.TempDir(), "elsewhere.json")
		if err := os.Rename(path, target); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("unknown case %q", how)
	}
	return target
}

func passkeyServerFrame() proto.Server {
	return proto.Server{Apron: 10, Auth: []string{"webauthn", "token"}}
}
