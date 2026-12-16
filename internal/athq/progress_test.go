package athq

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestProgressStaysSilentWhenDisabled(t *testing.T) {
	var buf bytes.Buffer
	p := newProgress(&buf, false)
	p.update("RUNNING", time.Second)
	p.clear()
	if buf.Len() != 0 {
		t.Errorf("got = %q, want nothing written", buf.String())
	}
}

func TestProgressOverwritesItsOwnLine(t *testing.T) {
	var buf bytes.Buffer
	p := newProgress(&buf, true)
	p.update("RUNNING", 1500*time.Millisecond)
	if got := buf.String(); !strings.Contains(got, "RUNNING 1.5s") {
		t.Errorf("got = %q, want it to contain %q", got, "RUNNING 1.5s")
	}
	if !strings.HasPrefix(buf.String(), "\r") {
		t.Error("got no carriage return, want the line rewritten in place")
	}
}
