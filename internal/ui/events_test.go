package ui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// clientEvents returns the names of internal/client's event types: those
// with an event() method.
func clientEvents(t *testing.T) map[string]bool {
	t.Helper()
	evs := map[string]bool{}
	for _, f := range parseDir(t, filepath.Join("..", "client")) {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Name.Name != "event" || fn.Recv == nil || len(fn.Recv.List) != 1 {
				continue
			}
			if id, ok := fn.Recv.List[0].Type.(*ast.Ident); ok {
				evs[id.Name] = true
			}
		}
	}
	if len(evs) == 0 {
		t.Fatal("no event types found in internal/client")
	}
	return evs
}

// parseDir parses the non-test Go files of dir.
func parseDir(t *testing.T, dir string) map[string]*ast.File {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]*ast.File{}
	for _, n := range names {
		if strings.HasSuffix(n, "_test.go") {
			continue
		}
		src, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(token.NewFileSet(), n, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(n)] = f
	}
	return files
}

// caseEvent returns the client event type a case clause names, or "".
func caseEvent(e ast.Expr, evs map[string]bool) string {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	if x, ok := sel.X.(*ast.Ident); !ok || x.Name != "client" || !evs[sel.Sel.Name] {
		return ""
	}
	return sel.Sel.Name
}

// TestEventOneSwitch pins the 2026-12-15 health review's #2: a session
// event is switched on in one place, (*Shell).event in events.go, and
// each of its cases calls its named steps in the order event's comment
// gives (a plain field write in a case is not checked). A new event is
// then added in one case, not in a subset of seven switches. The goldens
// pin that the behavior did not change.
func TestEventOneSwitch(t *testing.T) {
	evs := clientEvents(t)
	var event *ast.FuncDecl
	for name, f := range parseDir(t, ".") {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if name == "events.go" && fn.Name.Name == "event" && fn.Recv != nil {
				event = fn
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				cc, ok := n.(*ast.CaseClause)
				if !ok {
					return true
				}
				for _, e := range cc.List {
					if ev := caseEvent(e, evs); ev != "" {
						t.Errorf("%s: %s has a case client.%s; session events are switched on in events.go's event only", name, fn.Name.Name, ev)
					}
				}
				return true
			})
		}
	}
	if event == nil {
		t.Fatal("events.go has no event method")
	}

	// The steps' ranks, from event's comment: log, rooms, pane, notices,
	// state rows, (the shell's fields), follow-up.
	rank := func(name string) int {
		switch {
		case name == "roomlessNotice":
			return 4
		case strings.HasPrefix(name, "log"):
			return 1
		case strings.HasPrefix(name, "rooms") && name != "roomsHints",
			name == "roomRecovery", name == "roomRecovered", name == "roomLearned",
			name == "sideRooms", name == "you", name == "unreadEvent", name == "forgetRead":
			return 2
		case strings.HasPrefix(name, "pane"), name == "dirtyPanes", name == "prunePanes":
			return 3
		case strings.HasPrefix(name, "notices"), name == "heardOn":
			return 4
		case strings.HasPrefix(name, "rows"), name == "pend":
			return 5
		case name == "connState", name == "serverFrame", name == "bellEvent", name == "noteScope":
			return 6
		case strings.HasPrefix(name, "follow"):
			return 7
		}
		return 0
	}
	// M2.4d (C1): the long room cases stay steps of their own: their
	// sidebar work is that step and sideRooms, nothing else.
	wantStep := map[string]string{
		"RoomsListed":  "roomsListed",
		"SignedIn":     "roomsSignedIn",
		"StateChanged": "roomsState",
	}
	seen := map[string]bool{}
	ast.Inspect(event.Body, func(n ast.Node) bool {
		cc, ok := n.(*ast.CaseClause)
		if !ok {
			return true
		}
		var names []string
		for _, e := range cc.List {
			if ev := caseEvent(e, evs); ev != "" {
				names = append(names, ev)
				if seen[ev] {
					t.Errorf("event has two cases of client.%s", ev)
				}
				seen[ev] = true
			}
		}
		last, lastName := 0, ""
		calls := map[string]bool{}
		for _, st := range cc.Body {
			ast.Inspect(st, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				calls[sel.Sel.Name] = true
				if r := rank(sel.Sel.Name); r != 0 {
					if r < last {
						t.Errorf("case %v: %s runs after %s, against the order of event's comment", names, sel.Sel.Name, lastName)
					}
					last, lastName = r, sel.Sel.Name
				}
				return true
			})
		}
		for _, ev := range names {
			step, ok := wantStep[ev]
			if !ok {
				continue
			}
			if !calls[step] {
				t.Errorf("case client.%s does not call %s", ev, step)
			}
			for c := range calls {
				if rank(c) == 2 && c != step && c != "sideRooms" {
					t.Errorf("case client.%s calls %s: its sidebar work belongs in %s", ev, c, step)
				}
			}
		}
		return false
	})
	for ev := range wantStep {
		if !seen[ev] {
			t.Errorf("event has no case client.%s", ev)
		}
	}
	// The events event's comment names as having no case; any other event
	// without one would be dropped without a word.
	noCase := map[string]bool{"CheckpointMoved": true, "UserRemoved": true, "RoomRestarted": true, "RoomList": true}
	for ev := range evs {
		switch {
		case seen[ev] && noCase[ev]:
			t.Errorf("client.%s has a case; drop it from noCase and from event's comment", ev)
		case !seen[ev] && !noCase[ev]:
			t.Errorf("event has no case client.%s: add one, or name it in noCase and event's comment", ev)
		}
	}
}
