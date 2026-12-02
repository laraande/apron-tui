package proto

import (
	"log/slog"
	"sync"
)

// Mux dispatches notifications by method. Notifications with unknown methods
// are ignored (§1). It implements Handler, and handlers may be added while a
// Conn dispatches to it, such as when a capability appears.
type Mux struct {
	mu       sync.RWMutex
	handlers map[string]func(Frame)
	onError  func(*Error)
	log      *slog.Logger
}

// NewMux returns an empty Mux. log may be nil.
func NewMux(log *slog.Logger) *Mux {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Mux{handlers: make(map[string]func(Frame)), log: log}
}

// Handle registers fn for method, replacing an earlier one.
func (m *Mux) Handle(method string, fn func(Frame)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handlers[method] = fn
}

// HandleConnError registers fn for errors without an id (§1.1).
func (m *Mux) HandleConnError(fn func(*Error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onError = fn
}

// On registers fn for method with params decoded into T. Params that do not
// decode as T are logged and dropped, like an invalid frame.
func On[T any](m *Mux, method string, fn func(T)) {
	m.Handle(method, func(f Frame) {
		v, err := DecodeParams[T](f)
		if err != nil {
			m.log.Debug("dropped notification with invalid params", "method", method, "reason", err.Error())
			return
		}
		fn(v)
	})
}

// Notification implements Handler.
func (m *Mux) Notification(f Frame) {
	m.mu.RLock()
	fn := m.handlers[f.Method]
	m.mu.RUnlock()
	if fn != nil {
		fn(f)
	}
}

// ConnError implements Handler.
func (m *Mux) ConnError(e *Error) {
	m.mu.RLock()
	fn := m.onError
	m.mu.RUnlock()
	if fn != nil {
		fn(e)
	}
}
