package config

import (
	"net/netip"
	"slices"
	"testing"
)

func TestWhatASaveGivesAProfilesJobs(t *testing.T) {
	t.Parallel()
	base := func() *Settings {
		return changed(func(h *Host, p *Profile) {
			h.Egress = Egress{IPv6: true, Block6: []netip.Prefix{netip.MustParsePrefix("2001:db8::/32")}}
			p.Capabilities, p.Mounts = []string{"KILL"}, []Mount{{Source: "cache", Target: "/cache"}, {Source: "/srv", Target: "/srv", ReadOnly: true}}
		})
	}
	for name, tc := range map[string]struct {
		edit func(h *Host, p *Profile)
		want []string
	}{
		"nothing":             {func(*Host, *Profile) {}, nil},
		"more room":           {func(_ *Host, p *Profile) { p.Memory *= 2; p.Image = "build" }, nil},
		"the internet":        {func(h *Host, _ *Profile) { h.Egress.Internet = true }, []string{"hosts[h].network.egress"}},
		"a range let go":      {func(h *Host, _ *Profile) { h.Egress.Block6 = nil }, []string{"hosts[h].network.egress"}},
		"less network":        {func(h *Host, _ *Profile) { h.Egress = Egress{} }, nil},
		"a capability":        {func(_ *Host, p *Profile) { p.Capabilities = []string{"KILL", "CHOWN"} }, []string{"profiles[p].container.capabilities"}},
		"Docker's own":        {func(_ *Host, p *Profile) { p.Capabilities = []string{"docker-default"} }, []string{"profiles[p].container.capabilities"}},
		"one capability less": {func(_ *Host, p *Profile) { p.Capabilities = nil }, nil},
		"root":                {func(_ *Host, p *Profile) { p.AllowRoot = true }, []string{"profiles[p].container.allow_root"}},
		"escalation":          {func(_ *Host, p *Profile) { p.AllowPrivilegeEscalation = true }, []string{"profiles[p].container.allow_privilege_escalation"}},
		"the daemon":          {func(_ *Host, p *Profile) { p.DockerSocket = true }, []string{"profiles[p].container.docker_socket"}},
		"privileged":          {func(_ *Host, p *Profile) { p.Privileged = true }, []string{"profiles[p].container.privileged"}},
		"a folder":            {func(_ *Host, p *Profile) { p.Mounts = append(p.Mounts, Mount{Source: "/data", Target: "/data"}) }, []string{"profiles[p].container.mounts"}},
		"a folder to write":   {func(_ *Host, p *Profile) { p.Mounts[1].ReadOnly = false }, []string{"profiles[p].container.mounts"}},
		"a folder elsewhere":  {func(_ *Host, p *Profile) { p.Mounts[1].Target = "/other" }, nil},
		"a folder less":       {func(_ *Host, p *Profile) { p.Mounts = p.Mounts[:1] }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			before, after := base(), base()
			h, p := after.Hosts["h"], after.Profiles["p"]
			tc.edit(&h, &p)
			after.Hosts["h"], after.Profiles["p"] = h, p
			var got []string
			for _, f := range WhileLeaving(before, after, []string{"p", "p"}, []string{"p"}) {
				if got = append(got, f.Path); f.Code != codeRepositoryLeaving || !f.Valid() {
					t.Errorf("%+v, want repository_leaving", f)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("refused at %q, want %q", got, tc.want)
			}
			if bad := WhileLeaving(before, after, nil, []string{"p"}); bad != nil {
				t.Errorf("with nobody leaving: %+v, want it saved", bad)
			}
		})
	}
	t.Run("another host", func(t *testing.T) {
		t.Parallel()
		before, after := base(), base()
		p := after.Profiles["p"]
		after.Hosts["nas"], p.Hosts = after.Hosts["h"], []string{"h", "nas"}
		after.Profiles["p"] = p
		if bad := WhileLeaving(before, after, []string{"p"}, nil); len(bad) != 1 || bad[0].Path != "profiles[p].hosts" {
			t.Errorf("%+v, want profiles[p].hosts refused", bad)
		}
	})
	t.Run("another host for a profile that has every one", func(t *testing.T) {
		t.Parallel()
		before, after := base(), base()
		for _, s := range []*Settings{before, after} {
			p := s.Profiles["p"]
			p.Hosts = []string{"*"}
			s.Profiles["p"] = p
		}
		after.Hosts["nas"] = after.Hosts["h"]
		if bad := WhileLeaving(before, after, []string{"p"}, nil); bad != nil {
			t.Errorf("%+v, want it saved: it had the hosts to come too", bad)
		}
		wide := after.Hosts["h"]
		wide.Egress = Egress{Internet: true}
		after.Hosts["nas"] = wide
		if bad := WhileLeaving(before, after, []string{"p"}, nil); len(bad) != 1 || bad[0].Path != "hosts[nas].network.egress" {
			t.Errorf("%+v, want hosts[nas].network.egress refused: no host had the internet", bad)
		}
		delete(after.Hosts, "nas")
		h := after.Hosts["h"]
		h.Egress.Internet = true
		after.Hosts["h"] = h
		if bad := WhileLeaving(before, after, []string{"p"}, nil); len(bad) != 1 || bad[0].Path != "hosts[h].network.egress" {
			t.Errorf("%+v, want hosts[h].network.egress refused", bad)
		}
	})
}
