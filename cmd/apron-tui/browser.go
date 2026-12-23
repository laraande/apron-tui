package main

import (
	"slices"
	"strings"

	"github.com/laraande/apron-tui/internal/ui"
)

// envBrowser is $BROWSER for Enter in the UI's links view (docs/DESIGN.md
// §9.3): one command and its arguments, split at white space and read by no
// shell; nil when value is empty or only white space. A value with %s or a
// quote is not supported. A colon-separated list is one program's name.
func envBrowser(value string) *ui.EnvBrowser {
	words := strings.Fields(value)
	if len(words) == 0 {
		return nil
	}
	if strings.Contains(value, "%s") || strings.ContainsAny(value, `'"`) {
		return &ui.EnvBrowser{Unsupported: true}
	}
	return &ui.EnvBrowser{Start: func(url string) (<-chan int, error) {
		cmd, err := startDetached(words[0], append(slices.Clone(words[1:]), url)...)
		if err != nil {
			return nil, err
		}
		ended := make(chan int, 1)
		go func() {
			_ = cmd.Wait() // reaps it; -1 is a signal's status
			code := 0
			if cmd.ProcessState != nil {
				code = cmd.ProcessState.ExitCode()
			}
			ended <- code
		}()
		return ended, nil
	}}
}
