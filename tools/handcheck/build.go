package main

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var commitRE = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// buildClient builds the client from its checkout into dir.
func buildClient(checkout, pkg, dir string) (string, error) {
	bin := filepath.Join(dir, "client")
	return bin, goBuild(checkout, pkg, bin)
}

// buildServer builds the server at a commit, once: the binary is kept in
// cache/<commit>. The commit is read from the repository with git
// archive, so its checkout is left as it is.
func buildServer(repo, commit, pkg, cache string) (string, error) {
	if !commitRE.MatchString(commit) {
		return "", fmt.Errorf("server-commit %q: not a commit hash", commit)
	}
	out, err := exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", commit+"^{commit}").Output()
	if err != nil {
		return "", fmt.Errorf("%s has no commit %s (fetch it there first)", repo, commit)
	}
	full := strings.TrimSpace(string(out))
	dir := filepath.Join(cache, full)
	bin := filepath.Join(dir, "server")
	if _, err := os.Stat(bin); err == nil {
		return bin, nil
	}
	src := filepath.Join(dir, "src")
	os.RemoveAll(src)
	cmd := exec.Command("git", "-C", repo, "archive", "--format=tar", full)
	var tarball, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &tarball, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git archive %s: %v: %s", full, err, strings.TrimSpace(errb.String()))
	}
	if err := untar(&tarball, src); err != nil {
		return "", err
	}
	tmp := bin + ".tmp"
	if err := goBuild(src, pkg, tmp); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, bin); err != nil {
		return "", err
	}
	os.RemoveAll(src)
	return bin, nil
}

func goBuild(dir, pkg, out string) error {
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = dir
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go build %s in %s: %v\n%s", pkg, dir, err, b)
	}
	return nil
}

// untar writes a tar stream's regular files and directories under dir,
// refusing paths that leave it.
func untar(r io.Reader, dir string) error {
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(h.Name)
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return fmt.Errorf("archive path %q leaves the directory", h.Name)
		}
		p := filepath.Join(dir, name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, os.FileMode(h.Mode)&0o755|0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		}
		// Links and other types are skipped: a Go module needs neither.
	}
}
