// Package telemetry sends crash reports to Sentry, only for a user who
// turned them on (config.toml's crash_reports; docs/BACKLOG.md, "Crash and
// invariant reports with Sentry"). Until Start runs it sends nothing, and
// Recover only passes the panic on.
//
// A report holds no content: no server address, room or user id, message
// text, hostname, file path, or token. The exception's value is the panic
// value's Go type (for a runtime error, the runtime's own message, which
// names only types and numbers), never an error's text, which can hold a
// server's address or words. clean rebuilds every event from an allow-list
// before it leaves, whatever the SDK or an integration added.
package telemetry

import (
	"errors"
	"fmt"
	"path"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/getsentry/sentry-go"
)

// DSN is the apron-tui project's key on sentry.io. It is public and lets
// a client only send events, so an open-source binary can carry it.
const DSN = "https://1e3774d0eda1bd788bfa87e5068d5c05@o4512601865453568.ingest.us.sentry.io/4512601899597824"

// FlushTimeout is how long a report may take to leave before the panic
// goes on: a crash, so the user waits for it, but never long.
const FlushTimeout = 2 * time.Second

// serverName is sent in place of the SDK's default, the hostname.
const serverName = "apron-tui"

// Options configure Start.
type Options struct {
	// DSN is where reports go; "" is DSN.
	DSN string
	// Version is the build's version (main.version): the release is
	// apron-tui@<Version>, and "dev" reports to the development
	// environment.
	Version string
	// Transport replaces the HTTP transport, for tests.
	Transport sentry.Transport
}

var (
	hub  atomic.Pointer[sentry.Hub]
	sent sync.Map // kind -> struct{}: one report per kind per process
)

// Start turns reporting on. The returned stop sends what is left, for up
// to FlushTimeout, and turns reporting off again.
func Start(o Options) (stop func(), err error) {
	dsn := o.DSN
	if dsn == "" {
		dsn = DSN
	}
	env := "production"
	if o.Version == "" || o.Version == "dev" {
		env = "development"
	}
	c, err := sentry.NewClient(sentry.ClientOptions{
		Dsn:         dsn,
		Release:     "apron-tui@" + o.Version,
		Environment: env,
		ServerName:  serverName,
		// No integration: the default ones add the module list, the
		// environment's contexts, and source lines read from disk.
		Integrations:   func([]sentry.Integration) []sentry.Integration { return nil },
		MaxBreadcrumbs: -1,
		BeforeSend:     func(e *sentry.Event, _ *sentry.EventHint) *sentry.Event { return clean(e) },
		Transport:      o.Transport,
	})
	if err != nil {
		return func() {}, fmt.Errorf("crash reports: %w", err)
	}
	h := sentry.NewHub(c, sentry.NewScope())
	hub.Store(h)
	return func() {
		if hub.CompareAndSwap(h, nil) {
			c.Flush(FlushTimeout)
			c.Close()
		}
	}, nil
}

// On reports whether reporting is on: Start ran and its stop did not.
func On() bool { return hub.Load() != nil }

// Recover, deferred at the top of a goroutine, reports a panic there as
// kind (a fixed name such as "ui.update", one report per kind per
// process) and panics again with the same value, so what happens next is
// as without it: Bubble Tea's own recovery, or the crash. It must be the
// deferred function itself, as recover works only there.
func Recover(kind string) {
	r := recover()
	if r == nil {
		return
	}
	report(kind, r)
	panic(r)
}

// report sends one panic, unless reporting is off or kind was sent
// already, and waits up to FlushTimeout for it to leave.
func report(kind string, r any) {
	h := hub.Load()
	if h == nil {
		return
	}
	if _, dup := sent.LoadOrStore(kind, struct{}{}); dup {
		return
	}
	st := sentry.NewStacktrace()
	if st != nil {
		st.Frames = frames(st.Frames)
	}
	h.CaptureEvent(&sentry.Event{
		Level:    sentry.LevelFatal,
		Platform: "go",
		Tags:     tags(kind),
		Exception: []sentry.Exception{{
			Type:       fmt.Sprintf("%T", r),
			Value:      value(r),
			Stacktrace: st,
			Mechanism:  &sentry.Mechanism{Type: "panic", Handled: new(false)},
		}},
	})
	h.Flush(FlushTimeout)
}

// value is the exception's value: a runtime error's message, which the Go
// runtime writes from types and numbers only, else the panic value's type.
func value(r any) string {
	var re runtime.Error
	if err, ok := r.(error); ok && errors.As(err, &re) {
		return re.Error()
	}
	return fmt.Sprintf("panic of type %T", r)
}

func tags(kind string) map[string]string {
	return map[string]string{
		"kind": kind,
		"os":   runtime.GOOS,
		"arch": runtime.GOARCH,
		"go":   runtime.Version(),
	}
}

// allowedTags are the tag keys an event may carry.
var allowedTags = map[string]bool{"kind": true, "os": true, "arch": true, "go": true}

// frames keeps of each frame only the package, function, file name and
// line: no absolute path (it holds the builder's home folder, as only
// CI's cross-build uses -trimpath), no source lines, no variables. The
// reporter's own frames, Recover and report, are left out.
func frames(in []sentry.Frame) []sentry.Frame {
	out := make([]sentry.Frame, 0, len(in))
	for _, f := range in {
		if f.Module == pkgPath && (f.Function == "Recover" || f.Function == "report") {
			continue
		}
		file := f.Filename
		if f.AbsPath != "" {
			file = f.AbsPath
		}
		out = append(out, sentry.Frame{
			Function: f.Function,
			Module:   f.Module,
			Filename: path.Base(file),
			Lineno:   f.Lineno,
			InApp:    f.InApp,
		})
	}
	return out
}

// pkgPath is this package's import path, as sentry-go names a frame's
// module.
const pkgPath = "github.com/laraande/apron-tui/internal/telemetry"

// clean rebuilds e from the fields a crash report may carry, so nothing
// an integration, the scope, or a later change adds leaves the machine.
func clean(e *sentry.Event) *sentry.Event {
	out := &sentry.Event{
		EventID:     e.EventID,
		Level:       e.Level,
		Platform:    e.Platform,
		Release:     e.Release,
		Environment: e.Environment,
		Timestamp:   e.Timestamp,
		Sdk:         e.Sdk,
		ServerName:  serverName,
		Tags:        map[string]string{},
	}
	for k, v := range e.Tags {
		if allowedTags[k] {
			out.Tags[k] = v
		}
	}
	for _, x := range e.Exception {
		c := sentry.Exception{Type: x.Type, Value: x.Value}
		if x.Mechanism != nil {
			c.Mechanism = &sentry.Mechanism{Type: x.Mechanism.Type, Handled: x.Mechanism.Handled}
		}
		if x.Stacktrace != nil {
			c.Stacktrace = &sentry.Stacktrace{Frames: frames(x.Stacktrace.Frames)}
		}
		out.Exception = append(out.Exception, c)
	}
	return out
}
