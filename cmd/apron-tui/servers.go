package main

import (
	"slices"

	"github.com/laraande/apron-tui/internal/auth"
	"github.com/laraande/apron-tui/internal/config"
)

// sameServer reports whether a servers.toml entry names the normalized
// address addr (§1: addresses compare after normalization).
func sameServer(s config.Server, addr string) bool {
	n, err := auth.Normalize(s.Address)
	return err == nil && n == addr
}

// addServer adds addr to servers.toml unless it is listed
// (docs/DESIGN.md §7.1).
func addServer(dir, addr string) error {
	return config.UpdateServers(dir, func(list []config.Server) ([]config.Server, bool) {
		if slices.ContainsFunc(list, func(s config.Server) bool { return sameServer(s, addr) }) {
			return list, false
		}
		return append(list, config.Server{Address: addr}), true
	})
}

// removeServer removes every entry that names addr from servers.toml.
// removed is false when none did; the file is then left as it is.
func removeServer(dir, addr string) (removed bool, err error) {
	err = config.UpdateServers(dir, func(list []config.Server) ([]config.Server, bool) {
		kept := slices.DeleteFunc(slices.Clone(list), func(s config.Server) bool { return sameServer(s, addr) })
		removed = len(kept) != len(list)
		return kept, removed
	})
	return removed, err
}
