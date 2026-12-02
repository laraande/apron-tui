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
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(cfg.Servers, func(s config.Server) bool { return sameServer(s, addr) }) {
		return nil
	}
	return config.WriteServers(dir, append(cfg.Servers, config.Server{Address: addr}))
}

// removeServer removes every entry that names addr from servers.toml.
// removed is false when none did; the file is then left as it is.
func removeServer(dir, addr string) (removed bool, err error) {
	cfg, err := config.Load(dir)
	if err != nil {
		return false, err
	}
	kept := slices.DeleteFunc(slices.Clone(cfg.Servers), func(s config.Server) bool { return sameServer(s, addr) })
	if len(kept) == len(cfg.Servers) {
		return false, nil
	}
	return true, config.WriteServers(dir, kept)
}
