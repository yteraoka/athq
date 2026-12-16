package athq

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/yteraoka/athq/internal/core"
	"golang.org/x/term"
)

// progress draws a single self overwriting status line on stderr while a query
// is running. It stays silent when stderr is not a terminal so that logs and
// pipes are not polluted.
type progress struct {
	w       io.Writer
	enabled bool
	lastLen int
}

func newProgress(w io.Writer, enabled bool) *progress {
	return &progress{w: w, enabled: enabled}
}

func newStderrProgress() *progress {
	return newProgress(os.Stderr, isTerminal(os.Stderr))
}

func isTerminal(f *os.File) bool {
	return term.IsTerminal(int(f.Fd()))
}

func terminalWidth(f *os.File) int {
	w, _, err := term.GetSize(int(f.Fd()))
	if err != nil || w <= 0 {
		return 0
	}
	return w
}

func (p *progress) update(state string, elapsed time.Duration) {
	if !p.enabled {
		return
	}
	line := fmt.Sprintf("%s %s", state, core.FormatDuration(elapsed))
	pad := ""
	if n := p.lastLen - len(line); n > 0 {
		pad = strings.Repeat(" ", n)
	}
	_, _ = fmt.Fprintf(p.w, "\r%s%s", line, pad)
	p.lastLen = len(line)
}

func (p *progress) clear() {
	if !p.enabled || p.lastLen == 0 {
		return
	}
	_, _ = fmt.Fprintf(p.w, "\r%s\r", strings.Repeat(" ", p.lastLen))
	p.lastLen = 0
}
