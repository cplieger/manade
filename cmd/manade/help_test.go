package main

import (
	"bytes"
	"strings"
	"testing"
)

// Each command of the list has its own help, and that names it.
func TestHelp(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	var list bytes.Buffer
	if code := help(nil, &list, &list); code != 0 {
		t.Fatalf("manade help = %d: %s", code, &list)
	}
	for _, c := range commands {
		if !strings.Contains(list.String(), "\n  "+c.name) {
			t.Errorf("the list has no %s:\n%s", c.name, &list)
		}
		var out, errs bytes.Buffer
		if code := help([]string{c.name}, &out, &errs); code != 0 || !strings.Contains(out.String(), "manade "+c.name) && !strings.Contains(errs.String(), "manade "+c.name) {
			t.Errorf("manade help %s = %d, %q, %q; want its use", c.name, code, &out, &errs)
		}
	}
	for _, args := range [][]string{{"serve"}, {"host", "now"}} {
		var out, errs bytes.Buffer
		if code := help(args, &out, &errs); code != 2 || out.Len() != 0 || errs.Len() == 0 {
			t.Errorf("manade help %q = %d, %q, %q; want 2 and why", args, code, &out, &errs)
		}
	}
}
