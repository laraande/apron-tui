// Command repo-health measures a checkout of apron-tui the way
// docs/health/README.md says: lines by type, tests per line by package,
// and, from the output of the pinned dupl, gocyclo and gocognit, the clone
// groups, the functions and their complexity. It is repo tooling, not part
// of apron-tui; .github/scripts/health-measure.sh runs it.
//
//	repo-health -root <dir> -list
//	repo-health -root <dir> -date <YYYY-MM-DD> -commit <sha> -dupl <file> -cyclo <file> -cognit <file>
//
// -list prints the production Go files, the ones the other tools measure,
// one per line, relative to -root. Otherwise it writes one day's numbers
// as JSON: -dupl is the output of `dupl -files -t 60`, -cyclo of
// `gocyclo -avg`, -cognit of `gocognit -over 40`, each run in -root on
// the files -list printed.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "repo-health:", err)
		os.Exit(1)
	}
}

var (
	dateArg   = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	commitArg = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
)

func run(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("repo-health", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	root := fs.String("root", "", "the checkout to measure")
	list := fs.Bool("list", false, "print the production Go files")
	date := fs.String("date", "", "the day measured (YYYY-MM-DD)")
	commit := fs.String("commit", "", "the commit measured")
	duplFile := fs.String("dupl", "", "the output of dupl -files -t 60")
	cycloFile := fs.String("cyclo", "", "the output of gocyclo -avg")
	cognitFile := fs.String("cognit", "", "the output of gocognit -over 40")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *root == "" || fs.NArg() != 0 {
		return fmt.Errorf("usage: repo-health -root <dir> (-list | -date <day> -commit <sha> -dupl <file> -cyclo <file> -cognit <file>)")
	}
	files, err := Walk(*root)
	if err != nil {
		return err
	}
	if *list {
		for _, f := range files {
			if f.Type == Production {
				fmt.Fprintln(stdout, f.Path)
			}
		}
		return nil
	}
	if !dateArg.MatchString(*date) {
		return fmt.Errorf("-date %q is not YYYY-MM-DD", *date)
	}
	if !commitArg.MatchString(*commit) {
		return fmt.Errorf("-commit %q is not a commit id", *commit)
	}
	s := Measure(files)
	s.Date, s.Commit = *date, *commit
	for _, in := range []struct {
		file  string
		parse func(string, *Snapshot) error
	}{{*duplFile, parseDupl}, {*cycloFile, parseCyclo}, {*cognitFile, parseCognit}} {
		if in.file == "" {
			return fmt.Errorf("-dupl, -cyclo and -cognit are needed")
		}
		b, err := os.ReadFile(in.file)
		if err != nil {
			return err
		}
		if err := in.parse(string(b), &s); err != nil {
			return fmt.Errorf("%s: %w", in.file, err)
		}
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", " ")
	return enc.Encode(s)
}
