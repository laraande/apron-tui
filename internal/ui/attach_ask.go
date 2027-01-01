package ui

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/laraande/apron-tui/internal/sanitize"
)

// The questions about several files (slice M4.2b5, docs/briefs/M4.2b5.md):
// about those that are no pictures (B8), about the photos that could not be
// converted (B9), and before a send of files that don't all show (B15).

// severalAsk is the words of a question about two or more files. whole are
// the names with a symlink's target, brief with `→ a.png` in place of the
// name.
type severalAsk struct {
	whole, brief []sanitize.Safe
	size         string
	arrow        string
	// photos: the HEICs that could not be converted, why the first's reason.
	photos bool
	why    string
}

// severalAsk is the words about the files at idx of l.
func (m *Shell) severalAsk(l *attachLook, idx []int, stage int) severalAsk {
	q := severalAsk{photos: stage == 1, arrow: m.arrowOf()}
	var size int64
	for _, i := range idx {
		f := l.got[i].file
		size += f.Size
		whole, short := sanitize.Line(f.Name), sanitize.Line(f.Name)
		if f.Link {
			whole = sanitize.Line(whole.String() + " (" + q.arrow + sanitize.Line(f.RealPath).String() + ")")
			short = sanitize.Line(q.arrow + sanitize.Line(filepath.Base(f.RealPath)).String())
		}
		q.whole, q.brief = append(q.whole, whole), append(q.brief, short)
		if q.why == "" {
			q.why = f.Why
		}
	}
	q.size = fileSize(size, false)
	return q
}

func joinNames(names []sanitize.Safe) string {
	s := make([]string, len(names))
	for i, n := range names {
		s[i] = n.String()
	}
	return strings.Join(s, ", ")
}

// with is the question with the files named files.
func (q severalAsk) with(files string) string {
	if q.photos {
		return "can't convert " + files + ": " + q.why + "; attach them as they are? y/N"
	}
	return "attach " + files + " (" + q.size + ")? y/N"
}

func (q severalAsk) question() string { return q.with(joinNames(q.whole)) }

func (q severalAsk) short() string { return q.with(joinNames(q.brief)) }

// narrow is the short question in cells cells. For files that are no
// pictures: as many whole names as fit, then a count, never the count alone;
// where not one fits, the first is cut, not under 4 cells. For photos the
// count stands for the names (B9), then M4.2b4's B13 forms.
func (q severalAsk) narrow(cells int) string {
	fits := func(s string) bool { return sanitize.StringWidth(s) <= cells }
	n := len(q.brief)
	if q.photos {
		for _, s := range []string{q.with(strconv.Itoa(n) + " photos"), q.why + "; attach them as they are? y/N", "attach HEIC as they are? y/N"} {
			if fits(s) {
				return s
			}
		}
		return "attach HEIC as they are? y/N"
	}
	for k := n; k > 0; k-- {
		names := joinNames(q.brief[:k])
		if k < n {
			names += " and " + strconv.Itoa(n-k) + " more"
		}
		if s := q.with(names); fits(s) {
			return s
		}
	}
	// The name is cut; where even that leaves no room, the count takes
	// fewer cells, then `attach` goes, so that the size and y/N show.
	var s string
	for _, f := range []struct{ head, more string }{
		{"attach ", " and " + strconv.Itoa(n-1) + " more"},
		{"attach ", " +" + strconv.Itoa(n-1)},
		{"", " +" + strconv.Itoa(n-1)},
	} {
		tail := f.more + " (" + q.size + ")? y/N"
		name := q.cutFirst(cells - sanitize.StringWidth(f.head+tail))
		if s = f.head + name + tail; fits(s) {
			break
		}
	}
	return s
}

// cutFirst is the first name in n cells, not under 4, a symlink's arrow kept.
func (q severalAsk) cutFirst(n int) string {
	first := q.brief[0]
	n = max(n, 4)
	if first.Width() <= n {
		return first.String()
	}
	if name, ok := strings.CutPrefix(first.String(), q.arrow); ok {
		return q.arrow + cutName(sanitize.Line(name), max(n-sanitize.StringWidth(q.arrow), 2))
	}
	return cutName(first, n)
}

// sendAsk is the words of the question before files go that don't all have a
// row (B15).
type sendAsk struct {
	join  bool
	count int
	size  string
	room  sanitize.Safe
}

func (q sendAsk) with(room string) string {
	files := strconv.Itoa(q.count) + " files (" + q.size + ")"
	if q.join {
		return "join " + room + " and send " + files + "? y/N"
	}
	return "send " + files + " to " + room + "? y/N"
}

func (q sendAsk) question() string { return q.with(q.room.String()) }

// narrow cuts the room's name, never the count, the size or y/N; too narrow
// for 4 cells of it, the room goes, and then words.
func (q sendAsk) narrow(cells int) string {
	avail := cells - sanitize.StringWidth(q.with(""))
	if avail >= min(4, q.room.Width()) {
		return q.with(cutName(q.room, avail))
	}
	files := strconv.Itoa(q.count) + " files (" + q.size + ")? y/N"
	forms := []string{"send " + files}
	if q.join {
		forms = []string{"join and send " + files, "join, send " + files, "join+send " + files,
			"join+send " + strconv.Itoa(q.count) + " (" + q.size + ")? y/N"}
	}
	for _, s := range forms {
		if sanitize.StringWidth(s) <= cells {
			return s
		}
	}
	return forms[len(forms)-1]
}

// askSendFiles asks before files that don't all show are sent to ref, with a
// join where it is open to read (B15).
func (m *Shell) askSendFiles(files []*attachment, ref roomRef, join bool) {
	var size int64
	for _, a := range files {
		size += a.file.Size
	}
	q := sendAsk{join: join, count: len(files), size: fileSize(size, false), room: m.uploadRoom(ref)}
	m.askSend(files, ref, join, q.question(), q.question(), q.narrow)
}
