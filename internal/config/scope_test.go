package config

import "testing"

func TestScopeOfAKey(t *testing.T) {
	t.Parallel()
	for key, want := range map[string]Scope{
		"acme/app":        {Key: "acme/app", Owner: "acme", Repo: "app", Kind: ScopeRepo},
		"acme":            {Key: "acme", Owner: "acme", RunnerGroup: "Default", Kind: ScopeOrg},
		"enterprises/big": {Key: "enterprises/big", Owner: "big", RunnerGroup: "Default", Kind: ScopeEnterprise},
	} {
		got := ScopeOf(key)
		if got.Key != want.Key || got.Owner != want.Owner || got.Repo != want.Repo || got.RunnerGroup != want.RunnerGroup || got.Kind != want.Kind {
			t.Errorf("ScopeOf(%q) = %+v, want %+v", key, got, want)
		}
	}
}

func TestWhatAScopeServes(t *testing.T) {
	t.Parallel()
	s := Scope{Profiles: []string{"p"}, Leaving: []string{"old"}}
	if !s.Usable("p") || s.Usable("old") || !s.Serves("p") || !s.Serves("old") || s.Serves("q") {
		t.Errorf("scope %+v serves the wrong profiles", s)
	}
}
