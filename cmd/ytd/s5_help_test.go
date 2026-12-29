package main

import (
	"io"
	"os"
	"strings"
	"testing"
)

func s5Help(t *testing.T) string {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	run([]string{"--help"})
	w.Close()
	os.Stderr = old
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestS5HelpListsOptOutFlagsAndEnvDefaults(t *testing.T) {
	t.Setenv("YTD_NO_MOUSE", "")
	t.Setenv("YTD_NO_ALT_SCREEN", "")
	t.Setenv("YTD_NO_BELL", "")
	out := s5Help(t)
	for _, name := range []string{"-no-mouse", "-no-alt-screen", "-no-bell"} {
		if !strings.Contains(out, name) {
			t.Errorf("help missing %s: %s", name, out)
		}
	}
	if strings.Contains(out, "(default true)") {
		t.Errorf("opt-out flag defaulted true without env: %s", out)
	}
	t.Setenv("YTD_NO_MOUSE", "1")
	t.Setenv("YTD_NO_ALT_SCREEN", "yes")
	t.Setenv("YTD_NO_BELL", "on")
	out = s5Help(t)
	if got := strings.Count(out, "(default true)"); got != 3 {
		t.Errorf("env defaults true count = %d, want 3: %s", got, out)
	}
}
