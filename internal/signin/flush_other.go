//go:build !linux && !darwin

package signin

// flushInput does nothing where apron-tui is not built (docs/DESIGN.md
// targets linux and darwin): an answer typed ahead is then not dropped.
func flushInput(int) error { return nil }
