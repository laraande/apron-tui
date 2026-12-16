package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/persist"
)

// loadAccount is the one way login and tail read the account file of addr
// before connecting. A state, servers or server directory that is unsafe,
// or a directory where the file should be, is dirErr and nothing can
// help; a file that does not read (invalid, unsafe, too large, newer) is
// fileErr, which tail --save --replace writes over (a newer file never
// is). Both are nil when the account reads, or none is stored.
func loadAccount(store *auth.Store, stateDir, addr string) (a auth.Account, ok bool, fileErr, dirErr error) {
	if _, err := persist.CheckServerDir(stateDir, addr); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return auth.Account{}, false, nil, err
	}
	a, ok, fileErr = store.Load(addr)
	if fileErr != nil {
		// A directory in the file's place is no file to write over: the
		// save renames a file onto the path, which fails on a directory.
		path := filepath.Join(persist.ServerDir(stateDir, addr), auth.AccountFile)
		if fi, err := os.Lstat(path); err == nil && fi.IsDir() {
			return auth.Account{}, false, nil, fileErr
		}
	}
	return a, ok, fileErr, nil
}

// readAccount is loadAccount for a caller that refuses either error.
func readAccount(store *auth.Store, stateDir, addr string) (auth.Account, bool, error) {
	a, ok, fileErr, dirErr := loadAccount(store, stateDir, addr)
	if dirErr != nil {
		return a, false, dirErr
	}
	return a, ok, fileErr
}
