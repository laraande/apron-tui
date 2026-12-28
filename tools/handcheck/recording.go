package main

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"html/template"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The recording: the panes as rex drew them through the run, kept as
// frames and shown on the report in a frame stepper (docs/HANDCHECK.md,
// "The recording"). A frame is kept when any client pane differs from
// the frame before; a step a check was judged on, and a step that failed,
// always get a frame of their own.

const (
	maxFrames     = 600      // per scenario
	maxFrameBytes = 8 << 20  // per scenario: the frames' screens
	maxPageBytes  = 16 << 20 // the whole page
	frameOverhead = 1 << 10  // what the page adds per frame (its controls), counted in the caps
)

type paneShot struct {
	Name   string
	Screen template.HTML // redrawn from rex's capture
}

type frame struct {
	ID     int           // in capture order, from 1
	At     time.Duration // since the run started
	Check  int           // index into runner.checks
	Seq    int           // the step's number in the run: frames of one step share it
	Pos    string        // file:line
	Step   string
	Pane   string // the pane the step acts on
	Judged bool   // a see, see-not, seen or row held on this capture
	Failed bool   // the step failed on this capture
	Back   bool   // a seen held on an earlier frame: this one repeats its screens and time
	Err    string
	Gap    int // frames left out just before this one
	Panes  []paneShot
	raw    map[string]string // pane → capture, to compare
	size   int
}

// recorder keeps the frames while the scenario plays.
type recorder struct {
	start    time.Time
	frames   []frame
	bytes    int
	nextID   int
	captured int // frames kept as they were captured, before any thinning
	pending  int // frames thinned after the last one kept: the next frame's gap
}

func newRecorder() *recorder { return &recorder{start: time.Now()} }

// snap captures every client pane after step s (acting is the capture of
// s's pane already taken, or "") and keeps a frame when one differs from
// the frame before. force keeps it anyway. It returns the frame kept, or nil.
// Given the acting pane's capture unchanged, it captures nothing more: a
// check that waits polls one pane, not all of them, and the other panes
// are seen at its next change, when a check is judged or fails, and after
// each step that sends input.
func (r *runner) snap(s step, acting string, force bool) *frame {
	if r.rec == nil {
		return nil
	}
	if n := len(r.rec.frames); acting != "" && !force && n > 0 {
		if old, ok := r.rec.frames[n-1].raw[s.pane]; ok && old == acting {
			return nil
		}
	}
	names := make([]string, 0, len(r.panes))
	for p := range r.panes {
		names = append(names, p)
	}
	sort.Strings(names)
	raw := map[string]string{}
	for _, p := range names {
		if p == s.pane && acting != "" {
			raw[p] = acting
			continue
		}
		h, err := r.rex.capture(r.panes[p], true)
		if err != nil {
			continue // a pane rex no longer has: shown without it
		}
		raw[p] = h
	}
	return r.rec.add(r, s, raw, force)
}

func (rec *recorder) add(r *runner, s step, raw map[string]string, force bool) *frame {
	if len(raw) == 0 {
		return nil
	}
	if n := len(rec.frames); n > 0 && !force && sameCaptures(rec.frames[n-1].raw, raw) {
		return nil
	}
	// Memory stays bounded however long the run: thin as it goes, before
	// the new frame is added, so it is always there.
	if len(rec.frames) >= 2*maxFrames || rec.bytes >= 2*maxFrameBytes {
		var t int
		rec.frames, t = thin(rec.frames, maxFrames, maxFrameBytes)
		rec.pending += t
		rec.bytes = 0
		for _, f := range rec.frames {
			rec.bytes += f.size
		}
	}
	rec.nextID++
	rec.captured++
	f := frame{ID: rec.nextID, At: time.Since(rec.start), Check: len(r.checks) - 1, Seq: r.seq,
		Pos: shortPos(s.pos), Step: s.String(), Pane: s.pane, raw: raw, size: frameOverhead, Gap: rec.pending}
	rec.pending = 0
	names := make([]string, 0, len(raw))
	for p := range raw {
		names = append(names, p)
	}
	sort.Strings(names)
	for _, p := range names {
		h := redraw(raw[p])
		f.Panes = append(f.Panes, paneShot{Name: p, Screen: h})
		f.size += len(h)
	}
	rec.frames = append(rec.frames, f)
	rec.bytes += f.size
	return &rec.frames[len(rec.frames)-1]
}

func sameCaptures(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// pin makes sure step s has a frame showing capture h of its pane, the
// last one of the step, and returns it.
func (r *runner) pin(s step, h string) *frame {
	if r.rec == nil {
		return nil
	}
	if n := len(r.rec.frames); n > 0 {
		last := &r.rec.frames[n-1]
		if last.Seq == r.seq && last.raw[s.pane] == h {
			return last
		}
	}
	return r.snap(s, h, true)
}

// shown is the newest frame whose capture of pane shows text on one row,
// or nil: of the current check, or the last one before it, which is the
// screen the check began with. One from before the pane's latest start
// shows a client that has quit, and one from before its latest `size` step
// a screen of another size. Frames are samples: a text drawn and
// cleared between two captures is in none.
func (r *runner) shown(pane, text string) *frame {
	if r.rec == nil {
		return nil
	}
	for i := len(r.rec.frames) - 1; i >= 0; i-- {
		f := &r.rec.frames[i]
		if f.Back {
			continue // no capture of its own
		}
		if f.ID <= r.startedAt[pane] {
			return nil
		}
		if lineOf(strings.Split(runsText(parseRuns(f.raw[pane])), "\n"), text) >= 0 {
			return f
		}
		if f.Check != len(r.checks)-1 {
			return nil
		}
	}
	return nil
}

// again adds a frame for step s, which held on the earlier frame f: its
// screens and its time.
func (rec *recorder) again(r *runner, s step, f frame) *frame {
	rec.nextID++
	rec.captured++
	f.ID, f.Check, f.Seq = rec.nextID, len(r.checks)-1, r.seq
	f.Pos, f.Step, f.Pane = shortPos(s.pos), s.String(), s.pane
	f.Judged, f.Failed, f.Err, f.Back = true, false, "", true
	f.Gap, rec.pending = rec.pending, 0
	rec.frames = append(rec.frames, f)
	rec.bytes += f.size
	return &rec.frames[len(rec.frames)-1]
}

func shortPos(pos string) string {
	file, line, ok := strings.Cut(pos, ":")
	if !ok {
		return filepath.Base(pos)
	}
	return filepath.Base(file) + ":" + line
}

// thin keeps at most maxN frames, of at most maxB bytes: the failed frame
// and the last, then the judged frames, then each step's last frame, then the others,
// each group spread evenly over the run. The frames left out are counted in the Gap
// of the next frame kept; those after the last kept are returned.
func thin(fs []frame, maxN, maxB int) ([]frame, int) {
	total := 0
	for _, f := range fs {
		total += f.size
	}
	if len(fs) <= maxN && total <= maxB {
		return fs, 0
	}
	tier := func(i int) int {
		switch {
		case fs[i].Failed, i == len(fs)-1: // where the page opens; where the run ended
			return 0
		case fs[i].Judged:
			return 1
		case i == len(fs)-1 || fs[i+1].Seq != fs[i].Seq:
			return 2
		}
		return 3
	}
	keep := make([]bool, len(fs))
	n, b := 0, 0
	for t := 0; t <= 3; t++ {
		var c []int
		for i := range fs {
			if tier(i) == t {
				c = append(c, i)
			}
		}
		if t == 0 { // always kept
			for _, i := range c {
				keep[i] = true
				n++
				b += fs[i].size
			}
			continue
		}
		k := min(len(c), maxN-n)
		for k > 0 {
			sum := 0
			for _, i := range spread(c, k) {
				sum += fs[i].size
			}
			if b+sum <= maxB {
				break
			}
			// Shrink in proportion to the overshoot, by at least one.
			k = min(k-1, k*(maxB-b)/sum)
		}
		for _, i := range spread(c, max(k, 0)) {
			keep[i] = true
			n++
			b += fs[i].size
		}
	}
	var out []frame
	gap := 0
	for i, f := range fs {
		if !keep[i] {
			gap += 1 + f.Gap
			continue
		}
		f.Gap += gap
		gap = 0
		out = append(out, f)
	}
	return out, gap
}

// spread picks k of c, evenly.
func spread(c []int, k int) []int {
	if k >= len(c) {
		return c
	}
	out := make([]int, 0, k)
	for i := range k {
		out = append(out, c[(2*i+1)*len(c)/(2*k)])
	}
	return out
}

// The stepper, as the report draws it.

type recView struct {
	Frames            []frameView
	Steps             []stepView
	Start             int // the frame shown first, from 1
	Captured, LeftOut int
	Secs              string
	CSS               template.CSS // only numbers go in
}

type frameView struct {
	N, Of, Prev, Next  int // Prev and Next are 0 at the ends
	Time, Pos, Step    string
	Check, Pane, Err   string
	Judged, Failed     bool
	Gap                int
	Panes              []paneView
	MultiPane, Initial bool
}

type paneView struct {
	Name   string
	Screen template.HTML
	Acting bool
}

type stepView struct {
	Check, Status   string // a check's heading, when set
	Step, Line      string
	To, Frames, Gap int
	Class           string
	Judged, Failed  bool
}

// recording thins the frames to the caps (budget: the bytes the rest of
// the page leaves) and draws them; it sets each shot's frame number.
func (rec *recorder) view(checks []checkReport, budget int) *recView {
	if rec == nil || len(rec.frames) == 0 {
		return nil
	}
	fs, tail := thin(rec.frames, maxFrames, min(maxFrameBytes, budget))
	v := &recView{Captured: rec.captured, LeftOut: rec.pending + tail}
	for _, f := range fs {
		v.LeftOut += f.Gap
	}
	var end time.Duration
	for _, f := range fs { // a Back frame has an earlier time
		end = max(end, f.At)
	}
	v.Secs = fmt.Sprintf("%.1f", end.Seconds())
	num := map[int]int{} // frame ID → its number on the page
	for i, f := range fs {
		num[f.ID] = i + 1
	}
	for ci := range checks {
		c := &checks[ci]
		for si := range c.Steps {
			c.Steps[si].Frame = num[c.Steps[si].FrameID]
		}
	}
	for i, f := range fs {
		if f.Check < len(checks) && checks[f.Check].FirstFrame == 0 {
			checks[f.Check].FirstFrame = i + 1
		}
	}
	// The run opens where the first failed check ended, or at the start.
	v.Start = 1
	for ci, c := range checks {
		if c.Status != "fail" {
			continue
		}
		// Its last frame, or the last before it when it has none.
		for i, f := range fs {
			if f.Check <= ci {
				v.Start = i + 1
			}
		}
		break
	}
	var css strings.Builder
	group := -1
	for i, f := range fs {
		n := i + 1
		fv := frameView{N: n, Of: len(fs), Time: fmt.Sprintf("+%.1f s", f.At.Seconds()),
			Pos: f.Pos, Step: f.Step, Pane: f.Pane, Err: f.Err, Judged: f.Judged && !f.Failed,
			Failed: f.Failed, Gap: f.Gap, MultiPane: len(f.Panes) > 1, Initial: n == v.Start}
		if f.Check < len(checks) {
			fv.Check = checks[f.Check].Label
		}
		if n > 1 {
			fv.Prev = n - 1
		}
		if n < len(fs) {
			fv.Next = n + 1
		}
		for _, p := range f.Panes {
			fv.Panes = append(fv.Panes, paneView{Name: p.Name, Screen: p.Screen, Acting: p.Name == f.Pane && len(f.Panes) > 1})
		}
		v.Frames = append(v.Frames, fv)
		// The step list: one entry per step, at its last frame.
		if i == 0 || fs[i-1].Seq != f.Seq {
			if i == 0 || fs[i-1].Check != f.Check {
				st := ""
				if f.Check < len(checks) {
					st = checks[f.Check].Status
				}
				v.Steps = append(v.Steps, stepView{Check: fv.Check, Status: st})
			}
			group++
			v.Steps = append(v.Steps, stepView{Step: f.Step, Line: posLine(f.Pos), Class: "s" + strconv.Itoa(group), Gap: f.Gap})
		}
		sv := &v.Steps[len(v.Steps)-1]
		sv.To = n
		sv.Frames++
		sv.Judged = sv.Judged || fv.Judged
		sv.Failed = sv.Failed || f.Failed
		ns := strconv.Itoa(n)
		css.WriteString("#f" + ns + ":checked~.g .f" + ns + "{display:block}")
		css.WriteString("#f" + ns + ":checked~.g ." + sv.Class + "{background:#fff1e8;box-shadow:inset 3px 0 0 #ff4f00}")
	}
	v.CSS = template.CSS(css.String())
	return v
}

func posLine(pos string) string {
	if i := strings.LastIndexByte(pos, ':'); i >= 0 {
		return pos[i+1:]
	}
	return ""
}

// playback is the report's one script: play and pause, Home, End and
// Space. The page's Content Security Policy allows it by its hash, and no
// other; without it the stepper works with the labels and the arrow keys.
const playback = `(()=>{for(const rec of document.querySelectorAll(".rec")){
const rs=[...rec.querySelectorAll(":scope>input[type=radio]")];if(rs.length<2)continue;
const bar=document.createElement("div");bar.className="play";
const pp=document.createElement("button");pp.type="button";pp.className="pp";
const sp=document.createElement("span");sp.className="sp";sp.setAttribute("role","group");sp.setAttribute("aria-label","speed");
for(const[l,f]of[["0.5×",2],["1×",1],["2×",.5]]){const b=document.createElement("button");b.type="button";b.textContent=l;b.dataset.f=f;b.setAttribute("aria-pressed",f===1);sp.append(b)}
bar.append(pp,sp);rec.insertBefore(bar,rec.querySelector(".g"));
let timer=null,ms=1000;
const cur=()=>rs.findIndex(r=>r.checked);
const go=i=>{rs[i].checked=true};
const show=()=>{pp.textContent=timer?"⏸ pause":"▶ play";pp.setAttribute("aria-pressed",!!timer)};
const stop=()=>{clearInterval(timer);timer=null;show()};
const tick=()=>{const i=cur();if(i>=rs.length-1)stop();else go(i+1)};
const start=()=>{if(cur()>=rs.length-1)go(0);timer=setInterval(tick,ms);show()};
pp.addEventListener("click",()=>timer?stop():start());
sp.addEventListener("click",e=>{const b=e.target.closest("button");if(!b)return;ms=1000*b.dataset.f;for(const x of sp.children)x.setAttribute("aria-pressed",x===b);if(timer){clearInterval(timer);timer=setInterval(tick,ms)}});
document.addEventListener("click",e=>{const l=e.target.closest("label[for]");const r=l&&document.getElementById(l.htmlFor);if(!r||!rs.includes(r))return;stop();setTimeout(()=>r.focus({preventScroll:true}))});
rs.forEach(r=>r.addEventListener("keydown",e=>{
if(e.key==="Home"||e.key==="End"){stop();const t=rs[e.key==="Home"?0:rs.length-1];t.checked=true;t.focus();e.preventDefault()}
else if(e.key===" "){pp.click();e.preventDefault()}
else if(e.key.startsWith("Arrow")&&timer)stop()}));
show()}})();`

// playbackHash is the script's hash, as the Content Security Policy names it.
var playbackHash = func() string {
	h := sha256.Sum256([]byte(playback))
	return "sha256-" + base64.StdEncoding.EncodeToString(h[:])
}()
