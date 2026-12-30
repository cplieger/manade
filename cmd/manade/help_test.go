package main

import (
	"bytes"
	"strings"
	"testing"
)

// Each command that people type stands in the list and has its own help.
func TestHelp(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	var list bytes.Buffer
	if code := help(nil, &list, &list); code != 0 {
		t.Fatalf("manade help = %d: %s", code, &list)
	}
	for _, name := range []string{"control-plane", "host", "store", "admin", "version", "help"} {
		if !strings.Contains(list.String(), "\n  "+name) {
			t.Errorf("the list has no %s:\n%s", name, &list)
		}
		var out, errs bytes.Buffer
		if code := help([]string{name}, &out, &errs); code != 0 || !strings.Contains(out.String(), "manade "+name) && !strings.Contains(errs.String(), "manade "+name) {
			t.Errorf("manade help %s = %d, %q, %q; want its use", name, code, &out, &errs)
		}
	}
	for _, args := range [][]string{{"serve"}, {"host", "now"}} {
		var out, errs bytes.Buffer
		if code := help(args, &out, &errs); code != 2 || out.Len() != 0 || errs.Len() == 0 {
			t.Errorf("manade help %q = %d, %q, %q; want 2 and why", args, code, &out, &errs)
		}
	}
}
