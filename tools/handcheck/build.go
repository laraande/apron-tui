package main

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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

// refRE is what -ref takes: a branch, tag or commit name, never an
// option or a revision expression.
var refRE = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./-]*$`)

// buildServer builds the server at a commit, once: the binary is kept in
// cache/<commit>. The commit is read from the repository with git
// archive, so its checkout is left as it is.
func buildServer(repo, commit, pkg, cache string) (string, error) {
	if !commitRE.MatchString(commit) {
		return "", fmt.Errorf("server-commit %q: not a commit hash", commit)
	}
	full, err := resolve(repo, commit)
	if err != nil {
		return "", err
	}
	return buildCommit(repo, full, pkg, cache)
}

// buildClientAt builds the client at a branch (or tag, or commit) of its
// repository, as committed: no worktree or switch needed, and the
// checkout's own changes do not count. It returns the commit too.
func buildClientAt(repo, ref, pkg, cache string) (bin, commit string, err error) {
	if !refRE.MatchString(ref) || strings.Contains(ref, "..") {
		return "", "", fmt.Errorf("-ref %q: not a branch, tag or commit name", ref)
	}
	if commit, err = resolve(repo, ref); err != nil {
		return "", "", err
	}
	bin, err = buildCommit(repo, commit, pkg, cache)
	return bin, commit, err
}

// resolve is the full hash of rev's commit in repo.
func resolve(repo, rev string) (string, error) {
	rp := exec.Command("git", "-C", repo, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	rp.Env = cleanGitEnv(os.Environ())
	out, err := rp.Output()
	if err != nil {
		return "", fmt.Errorf("%s has no commit %s (fetch it there first)", repo, rev)
	}
	return strings.TrimSpace(string(out)), nil
}

// buildFlags are go build's flags for every build. -trimpath keeps the
// checkout's and the module cache's paths out of the binaries (and so out
// of a stack trace on a published screen).
var buildFlags = []string{"-trimpath"}

// buildCommit builds pkg at the full commit hash, once, into
// cache/<commit>-<hash of the package and the flags>. Builds of the same
// commit at once each use their own temporary folder, and each gets the
// binary.
func buildCommit(repo, full, pkg, cache string) (string, error) {
	h := sha256.Sum256([]byte(pkg + "\x00" + strings.Join(buildFlags, " ")))
	dir := filepath.Join(cache, full+"-"+hex.EncodeToString(h[:4]))
	bin := filepath.Join(dir, "bin")
	if _, err := os.Stat(bin); err == nil {
		return bin, nil
	}
	// Each build has its own source folder and half-built file: two runs
	// may build the same commit at once (two sessions on one server
	// commit), and the rename puts a whole binary in place either way.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	src, err := os.MkdirTemp(dir, "src-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(src)
	cmd := exec.Command("git", "-C", repo, "archive", "--format=tar", full)
	cmd.Env = cleanGitEnv(os.Environ())
	var tarball, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &tarball, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git archive %s: %w: %s", full, err, strings.TrimSpace(errb.String()))
	}
	if err := untar(&tarball, src); err != nil {
		return "", err
	}
	tmp := filepath.Join(src, "bin.tmp")
	if err := goBuild(src, pkg, tmp); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, bin); err != nil {
		return "", err
	}
	return bin, nil
}

func goBuild(dir, pkg, out string) error {
	cmd := exec.Command("go", append(append([]string{"build"}, buildFlags...), "-o", out, pkg)...)
	cmd.Dir = dir
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go build %s in %s: %w\n%s", pkg, dir, err, b)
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
		// IsLocal: relative, no "..", and not a reserved name. A ".." anywhere
		// is refused too, even when it would stay inside: git archive of a Go
		// module never writes one.
		if !filepath.IsLocal(h.Name) || strings.Contains(h.Name, "..") {
			return fmt.Errorf("archive path %q leaves the directory", h.Name)
		}
		p := filepath.Join(dir, filepath.Clean(h.Name))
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

// gitRepoVars are the variables that point git at a repository (`git
// rev-parse --local-env-vars`). A run started from a git hook or
// `git rebase --exec` has them set for the repository it runs in.
var gitRepoVars = map[string]bool{
	"GIT_ALTERNATE_OBJECT_DIRECTORIES": true, "GIT_CONFIG": true, "GIT_CONFIG_PARAMETERS": true,
	"GIT_CONFIG_COUNT": true, "GIT_OBJECT_DIRECTORY": true, "GIT_DIR": true, "GIT_WORK_TREE": true,
	"GIT_IMPLICIT_WORK_TREE": true, "GIT_GRAFT_FILE": true, "GIT_INDEX_FILE": true,
	"GIT_NO_REPLACE_OBJECTS": true, "GIT_REPLACE_REF_BASE": true, "GIT_PREFIX": true,
	"GIT_SHALLOW_FILE": true, "GIT_COMMON_DIR": true,
}

// cleanGitEnv is env without gitRepoVars, so git finds the repository
// from -C alone.
func cleanGitEnv(env []string) []string {
	var out []string
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if !gitRepoVars[k] && !strings.HasPrefix(k, "GIT_CONFIG_KEY_") && !strings.HasPrefix(k, "GIT_CONFIG_VALUE_") {
			out = append(out, kv)
		}
	}
	return out
}
