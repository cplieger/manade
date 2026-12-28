package config

import "testing"

func TestWhatARepositoryIsServed(t *testing.T) {
	t.Parallel()
	s := Repo{Profiles: []string{"p"}, Leaving: []string{"old"}}
	if !s.Usable("p") || s.Usable("old") || !s.Serves("p") || !s.Serves("old") || s.Serves("q") {
		t.Errorf("%+v is served the wrong profiles", s)
	}
}
