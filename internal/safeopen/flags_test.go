package safeopen

import (
	"syscall"
	"testing"
)

// Open asks for no controlling terminal and does not wait (M4.2a1, B2).
func TestOpenFlags(t *testing.T) {
	for name, flag := range map[string]int{"O_NOCTTY": syscall.O_NOCTTY, "O_NONBLOCK": syscall.O_NONBLOCK} {
		if readFlags&flag == 0 {
			t.Errorf("Open does not ask for %s", name)
		}
	}
}
