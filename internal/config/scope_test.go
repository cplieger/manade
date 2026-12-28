package config

import "testing"

func TestWhatAScopeServes(t *testing.T) {
	t.Parallel()
	s := Scope{Profiles: []string{"p"}, Leaving: []string{"old"}}
	if !s.Usable("p") || s.Usable("old") || !s.Serves("p") || !s.Serves("old") || s.Serves("q") {
		t.Errorf("scope %+v serves the wrong profiles", s)
	}
}
