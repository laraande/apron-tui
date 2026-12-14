// Package telemetry sends crash reports to Sentry, only for a user who
// turned them on (config.toml's crash_reports; docs/BACKLOG.md, "Crash and
// invariant reports with Sentry"). Until Start runs it sends nothing, and
// Recover leaves a panic alone: it does not even recover it.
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
	"reflect"
	"runtime"
	"runtime/debug"
	"strings"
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
	// apron-tui@<Version>. "dev" (no -X main.version) takes the module's
	// version from the build info; with none, or a dirty checkout's, it
	// reports to the development environment.
	Version string
	// Transport replaces the HTTP transport, for tests.
	Transport sentry.Transport
}

var (
	hub  atomic.Pointer[sentry.Hub]
	sent sync.Map // kind -> struct{}: one report per kind per process
)

// Start turns reporting on. The returned stop turns it off again; each
// report has left (or given up, after FlushTimeout) before Recover
// returns, so stop waits for nothing.
func Start(o Options) (stop func(), err error) {
	dsn := o.DSN
	if dsn == "" {
		dsn = DSN
	}
	version, env := release(o.Version, debug.ReadBuildInfo)
	c, err := sentry.NewClient(sentry.ClientOptions{
		Dsn:         dsn,
		Release:     "apron-tui@" + version,
		Environment: env,
		ServerName:  serverName,
		// No integration: the default ones add the module list, the
		// environment's contexts, and source lines read from disk.
		Integrations:   func([]sentry.Integration) []sentry.Integration { return nil },
		MaxBreadcrumbs: -1,
		BeforeSend:     func(e *sentry.Event, _ *sentry.EventHint) *sentry.Event { return clean(e) },
		Transport:      o.Transport,
		// The plain HTTP transport: its Close returns at once. The
		// telemetry buffer's Close waits on a report that can't leave,
		// a minute with the network gone (TestCrashWithoutNetworkIsQuick).
		DisableTelemetryBuffer: true,
	})
	if err != nil {
		return func() {}, fmt.Errorf("crash reports: %w", err)
	}
	h := sentry.NewHub(c, sentry.NewScope())
	hub.Store(h)
	return func() {
		if hub.CompareAndSwap(h, nil) {
			// report waited for its event already: nothing to flush.
			c.Close()
		}
	}, nil
}

// release is the version a report names, and its environment: v, else
// the module's version from the build info (go install, or go build of
// a clean checkout), else "dev" in development.
func release(v string, info func() (*debug.BuildInfo, bool)) (version, env string) {
	if v != "" && v != "dev" {
		return v, "production"
	}
	if bi, ok := info(); ok && bi != nil {
		if m := bi.Main.Version; m != "" && m != "(devel)" && !strings.HasSuffix(m, "+dirty") {
			return m, "production"
		}
	}
	return "dev", "development"
}

// On reports whether reporting is on: Start ran and its stop did not.
func On() bool { return hub.Load() != nil }

// Recover, deferred at the top of a goroutine, reports a panic there as
// kind (a fixed name such as "ui.update", one report per kind per
// process) and panics again with the same value, so what happens next is
// as without it: Bubble Tea's own recovery, or the crash. While reporting
// is off it does not recover at all, so a crash prints exactly as
// without it. It must be the deferred function itself, as recover works
// only there.
func Recover(kind string) {
	if hub.Load() == nil {
		return
	}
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
// Only the runtime's own types count: any type can have a RuntimeError
// method, and its text could be anything.
func value(r any) string {
	var re runtime.Error
	if err, ok := r.(error); ok && errors.As(err, &re) && fromRuntime(re) {
		return re.Error()
	}
	return fmt.Sprintf("panic of type %T", r)
}

// fromRuntime reports whether err's type is the runtime package's.
func fromRuntime(err error) bool {
	t := reflect.TypeOf(err)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.PkgPath() == "runtime"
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
