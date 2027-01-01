package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// rexer runs the rex command line. Tests replace it.
type rexer interface {
	run(args ...string) ([]byte, error)
}

type rexCLI struct{}

func (rexCLI) run(args ...string) ([]byte, error) {
	cmd := exec.Command("rex", args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("rex %s: %w: %s", strings.Join(args[:min(2, len(args))], " "), err, strings.TrimSpace(errb.String()))
	}
	return out.Bytes(), nil
}

// rexDriver places the run's panes in one window of a rex session: the
// server and up to four clients. Its blocks are labeled "hc …", so a later
// run finds and replaces them and leaves other blocks alone.
type rexDriver struct {
	r       rexer
	session string
	window  string // the window's label
}

const hcPrefix = "hc "

type rexBlock struct {
	ID       string `json:"block_id"`
	Label    string `json:"label"`
	WindowID string `json:"window_id"`
}

func (d *rexDriver) windowID() (string, error) {
	out, err := d.r.run("window", "list", "-s", d.session, "--json")
	if err != nil {
		return "", err
	}
	var l struct {
		Session string `json:"session_id"`
		Windows []struct {
			ID    string `json:"window_id"`
			Label string `json:"label"`
		} `json:"windows"`
	}
	if err := json.Unmarshal(out, &l); err != nil {
		return "", fmt.Errorf("rex window list: %w", err)
	}
	// Given a block (this terminal's, by default), keep its session from
	// here on: the run stays in it if the block closes or moves.
	if l.Session != "" {
		d.session = l.Session
	}
	for _, w := range l.Windows {
		if w.Label == d.window {
			return w.ID, nil
		}
	}
	return "", nil
}

func (d *rexDriver) blocks(windowID string) ([]rexBlock, error) {
	out, err := d.r.run("block", "list", "-s", d.session, "--json")
	if err != nil {
		return nil, err
	}
	var l struct {
		Blocks []rexBlock `json:"blocks"`
	}
	if err := json.Unmarshal(out, &l); err != nil {
		return nil, fmt.Errorf("rex block list: %w", err)
	}
	var in []rexBlock
	for _, b := range l.Blocks {
		if b.WindowID == windowID {
			in = append(in, b)
		}
	}
	return in, nil
}

// clear closes the blocks an earlier run left in the window.
func (d *rexDriver) clear() error {
	w, err := d.windowID()
	if err != nil || w == "" {
		return err
	}
	bs, err := d.blocks(w)
	if err != nil {
		return err
	}
	var ids []string
	for _, b := range bs {
		if strings.HasPrefix(b.Label, hcPrefix) {
			ids = append(ids, b.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	_, err = d.r.run(append([]string{"block", "close", "-s", d.session}, ids...)...)
	return err
}

// startServer opens the server's pane: in the window if it is there,
// beside the blocks of others, else in a new window.
func (d *rexDriver) startServer(argv []string) (string, error) {
	w, err := d.windowID()
	if err != nil {
		return "", err
	}
	var anchor string
	if w != "" {
		bs, err := d.blocks(w)
		if err != nil {
			return "", err
		}
		if len(bs) > 0 {
			anchor = bs[0].ID
		}
	}
	var out []byte
	if anchor == "" {
		args := []string{"window", "new", "-s", d.session, d.window, "--focus=false", "--keep-open", "--shell=none", "--json", "--"}
		out, err = d.r.run(append(args, argv...)...)
	} else {
		args := []string{"split", "-s", d.session, "-b", anchor, "--split", "right", "--focus=false", "--keep-open", "--shell", "none", "--json", "--"}
		out, err = d.r.run(append(args, argv...)...)
	}
	if err != nil {
		return "", err
	}
	id, err := firstBlock(out)
	if err != nil {
		return "", err
	}
	return id, d.label(id, hcPrefix+"server")
}

// startClient opens a client pane: pane 1 right of the server, the
// others below the one before.
func (d *rexDriver) startClient(anchor, dir string, ratio int, pane string, argv []string) (string, error) {
	args := []string{"split", "-s", d.session, "-b", anchor, "--split", dir, "--ratio", fmt.Sprint(ratio), "--keep-open", "--shell", "none", "--focus=false", "--json", "--"}
	out, err := d.r.run(append(args, argv...)...)
	if err != nil {
		return "", err
	}
	id, err := firstBlock(out)
	if err != nil {
		return "", err
	}
	return id, d.label(id, hcPrefix+"client "+pane)
}

// zoom makes the block fill its window, in every rex app that shows it.
func (d *rexDriver) zoom(block string) error {
	_, err := d.r.run("block", "zoom", "-s", d.session, "-b", block, "--on")
	return err
}

func firstBlock(out []byte) (string, error) {
	var r struct {
		BlockIDs []string `json:"block_ids"`
	}
	if err := json.Unmarshal(out, &r); err != nil || len(r.BlockIDs) == 0 {
		return "", fmt.Errorf("rex gave no block id: %s", strings.TrimSpace(string(out)))
	}
	return r.BlockIDs[0], nil
}

func (d *rexDriver) label(block, label string) error {
	_, err := d.r.run("block", "rename", "-s", d.session, "--", block, label)
	return err
}

func (d *rexDriver) close(block string) error {
	_, err := d.r.run("block", "close", "-s", d.session, block)
	return err
}

func (d *rexDriver) resize(block string, cols, rows int) error {
	_, err := d.r.run("block", "call", "-s", d.session, "-b", block, "resize", fmt.Sprintf(`{"columns":%d,"rows":%d}`, cols, rows))
	return err
}

// size is the block's size as rex has it, and whether a rex app that shows
// the block owns it.
func (d *rexDriver) size(block string) (z paneSize, owned bool, err error) {
	out, err := d.r.run("block", "call", "-s", d.session, "-b", block, "size")
	if err != nil {
		return paneSize{}, false, err
	}
	var a struct {
		Columns int     `json:"columns"`
		Rows    int     `json:"rows"`
		Owner   *string `json:"owner"`
	}
	if err := json.Unmarshal(out, &a); err != nil {
		return paneSize{}, false, fmt.Errorf("rex size: %w", err)
	}
	if a.Columns < 1 || a.Rows < 1 {
		return paneSize{}, false, fmt.Errorf("rex gave no size: %s", strings.TrimSpace(string(out)))
	}
	return paneSize{a.Columns, a.Rows}, a.Owner != nil, nil
}

// keys presses keys in the block. rex reads a key name without its case, so
// a capital letter A to Z alone (L) is sent as shift+l; the rest goes as
// written.
func (d *rexDriver) keys(block string, keys []string) error {
	args := []string{"send-key", "-s", d.session, "-b", block, "--"}
	for _, k := range keys {
		if len(k) == 1 && k[0] >= 'A' && k[0] <= 'Z' {
			k = "shift+" + strings.ToLower(k)
		}
		args = append(args, k)
	}
	_, err := d.r.run(args...)
	return err
}

func (d *rexDriver) send(block, text string) error {
	_, err := d.r.run("send", "-s", d.session, "-b", block, "--", text)
	return err
}

// capture is the block's screen as text, or as HTML with its styles.
func (d *rexDriver) capture(block string, asHTML bool) (string, error) {
	format := "text"
	if asHTML {
		format = "html"
	}
	out, err := d.r.run("capture", "-s", d.session, "-b", block, "--format="+format, "--trim")
	return string(out), err
}

// exited reports whether the block's program has ended, and how: its exit
// code, or a description when it did not exit normally.
func (d *rexDriver) exited(block string) (done bool, how string, err error) {
	out, err := d.r.run("block", "call", "-s", d.session, "-b", block, "process")
	if err != nil {
		return false, "", err
	}
	var p struct {
		LastExit json.RawMessage `json:"last_exit"`
	}
	if err := json.Unmarshal(out, &p); err != nil {
		return false, "", fmt.Errorf("rex process: %w", err)
	}
	if len(p.LastExit) == 0 || string(p.LastExit) == "null" {
		return false, "", nil
	}
	var e struct {
		Code *int `json:"exit_code"`
	}
	if json.Unmarshal(p.LastExit, &e) == nil && e.Code != nil {
		if *e.Code == 0 {
			return true, "", nil
		}
		return true, fmt.Sprintf("exit code %d", *e.Code), nil
	}
	return true, string(p.LastExit), nil
}

// closeWindow closes every block of the window but self (the terminal
// it runs in, if that is there): the runner's panes and those of a
// by-hand check, which stops what they run. rex removes the window with
// its last block; `rex window close` alone would leave the programs
// running. It returns how many blocks it closed.
func (d *rexDriver) closeWindow(self string) (int, error) {
	w, err := d.windowID()
	if err != nil || w == "" {
		return 0, err
	}
	bs, err := d.blocks(w)
	if err != nil {
		return 0, err
	}
	var ids []string
	for _, b := range bs {
		if b.ID != self {
			ids = append(ids, b.ID)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	_, err = d.r.run(append([]string{"block", "close", "-s", d.session}, ids...)...)
	return len(ids), err
}
