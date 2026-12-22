package config

import (
	"reflect"
	"testing"
)

// privilegeHosts are a closed host, an open one, one with an allow entry and
// no internet, a second closed one, and one with IPv6 and block6 entries.
const privilegeHosts = `"hosts": {"default": {}, "open": {"egress": {"open": true}},
	"lab": {"egress": {"internet": false, "allow": [{"to": "10.0.5.0/24", "ports": ["5432", "8000-8100"]}]}},
	"quiet": {}, "six": {"egress": {"ipv6": true, "block6": ["2001:db8:2::/48", "2001:db8:1::/48"]}}}`

func privilegeOf(t *testing.T, hosts, entry string) Privilege {
	t.Helper()
	cfg, err := parseWith(nil, mixed, `{`+hosts+`, "repositories": {"github:501": {"default_profile": "p", "write_variable": true}}, "profiles": {"p": `+entry+`}}`)
	if err != nil {
		t.Fatalf("parse %s: %v", entry, err)
	}
	return cfg.Privilege("p")
}

// A profile's privilege is its elevated fields with their values and the
// posture of each host it lists (design §9.5 "A permission change replaces
// the group", "A start requires its host posture").
func TestAProfilesPrivilege(t *testing.T) {
	cases := map[string]struct {
		entry string
		want  Privilege
	}{
		"a confined profile on a closed host": {
			`{"cpus": 3, "hosts": ["default"]}`,
			Privilege{Postures: map[string]Posture{"default": {Internet: true}}},
		},
		"capabilities and root on a closed host and an allow-listed one": {
			`{"allow_root": true, "capabilities": ["NET_ADMIN", "CHOWN"], "hosts": ["default", "lab"], "access": ["github:501"]}`,
			Privilege{
				Grants: []string{"capabilities=CHOWN,NET_ADMIN", "allow_root"},
				Postures: map[string]Posture{
					"default": {Internet: true},
					"lab":     {Allow: []string{"tcp 10.0.5.0/24 5432,8000-8100"}},
				},
			},
		},
		"a host with IPv6 and block6 entries": {
			`{"hosts": ["six"]}`,
			Privilege{Postures: map[string]Posture{"six": {Internet: true, IPv6: true, Block6: []string{"2001:db8:1::/48", "2001:db8:2::/48"}}}},
		},
		"the host's socket, privileged and a mount on an open host": {
			`{"privileged": true, "docker": "host-socket", "mounts": [{"volume": "cache", "target": "/cache"}, {"bind": "/srv/data", "target": "/data", "read_only": true}], "hosts": ["open"], "access": ["github:501"]}`,
			Privilege{
				Grants:   []string{"docker=host-socket", "privileged", `mounts=volume "cache" "/cache" rw;bind "/srv/data" "/data" ro`},
				Postures: map[string]Posture{"open": {Open: true, Internet: true}},
			},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if got := privilegeOf(t, privilegeHosts, c.entry); !reflect.DeepEqual(got, c.want) {
				t.Errorf("privilege = %+v, want %+v", got, c.want)
			}
		})
	}
}

// A change of the privilege is a change of an elevated field, of a listed
// host's posture, or of which elevated hosts the profile lists; a closed
// host added or removed and a runtime change are none (design §9.5 "A
// permission change replaces the group").
func TestAPrivilegeChange(t *testing.T) {
	const base = `{"allow_root": true, "capabilities": ["NET_ADMIN"], "hosts": ["default", "lab"], "access": ["github:501"]}`
	from := privilegeOf(t, privilegeHosts, base)
	cases := map[string]struct {
		hosts, entry string
		changes      bool
	}{
		"the same profile":    {privilegeHosts, base, false},
		"a runtime change":    {privilegeHosts, `{"cpus": 3, "allow_root": true, "capabilities": ["NET_ADMIN"], "hosts": ["default", "lab"], "access": ["github:501"]}`, false},
		"a capability added":  {privilegeHosts, `{"allow_root": true, "capabilities": ["NET_ADMIN", "CHOWN"], "hosts": ["default", "lab"], "access": ["github:501"]}`, true},
		"root taken away":     {privilegeHosts, `{"capabilities": ["NET_ADMIN"], "hosts": ["default", "lab"], "access": ["github:501"]}`, true},
		"made confined":       {privilegeHosts, `{"hosts": ["default", "lab"], "access": ["github:501"]}`, true},
		"a closed host added": {privilegeHosts, `{"allow_root": true, "capabilities": ["NET_ADMIN"], "hosts": ["default", "lab", "quiet"], "access": ["github:501"]}`, false},
		"a closed host gone":  {privilegeHosts, `{"allow_root": true, "capabilities": ["NET_ADMIN"], "hosts": ["lab"], "access": ["github:501"]}`, false},
		"an open host added":  {privilegeHosts, `{"allow_root": true, "capabilities": ["NET_ADMIN"], "hosts": ["default", "lab", "open"], "access": ["github:501"]}`, true},
		"the allow host gone": {privilegeHosts, `{"allow_root": true, "capabilities": ["NET_ADMIN"], "hosts": ["default"], "access": ["github:501"]}`, true},
		"a listed host's internet off": {
			`"hosts": {"default": {"egress": {"internet": false}}, "lab": {"egress": {"internet": false, "allow": [{"to": "10.0.5.0/24", "ports": ["5432", "8000-8100"]}]}}}`,
			base, true,
		},
		"an allow entry's port added": {
			`"hosts": {"default": {}, "lab": {"egress": {"internet": false, "allow": [{"to": "10.0.5.0/24", "ports": ["5432", "8000-8101"]}]}}}`,
			base, true,
		},
		"an unlisted host changed": {
			`"hosts": {"default": {}, "open": {"egress": {"internet": false}}, "lab": {"egress": {"internet": false, "allow": [{"to": "10.0.5.0/24", "ports": ["5432", "8000-8100"]}]}}}`,
			base, false,
		},
	}
	t.Run("mounts whose paths hold spaces", func(t *testing.T) {
		mount := func(source, target string) string {
			return `{"mounts": [{"bind": "` + source + `", "target": "` + target + `", "read_only": true}], "hosts": ["default"], "access": ["github:501"]}`
		}
		from, to := privilegeOf(t, privilegeHosts, mount("/x /y", "/z")), privilegeOf(t, privilegeHosts, mount("/x", "/y /z"))
		if !from.Changes(&to) {
			t.Errorf("Changes = false for %+v to %+v, want another mount a change", from, to)
		}
	})
	t.Run("a listed host's IPv6 and block6", func(t *testing.T) {
		const entry = `{"hosts": ["six"]}`
		six := func(egress string) string { return `"hosts": {"six": {"egress": {` + egress + `}}}` }
		from := privilegeOf(t, six(`"ipv6": true, "block6": ["2001:db8:1::/48", "2001:db8:2::/48"]`), entry)
		for name, c := range map[string]struct {
			egress  string
			changes bool
		}{
			"ipv6 turned off":         {``, true},
			"a block6 entry removed":  {`"ipv6": true, "block6": ["2001:db8:1::/48"]`, true},
			"a block6 entry added":    {`"ipv6": true, "block6": ["2001:db8:1::/48", "2001:db8:2::/48", "2001:db8:3::/48"]`, true},
			"the entries reordered":   {`"ipv6": true, "block6": ["2001:db8:2::/48", "2001:db8:1::/48"]`, false},
			"block6 entries replaced": {`"ipv6": true, "block6": ["2001:db8:1::/48", "2001:db8:4::/48"]`, true},
		} {
			to := privilegeOf(t, six(c.egress), entry)
			if got := from.Changes(&to); got != c.changes {
				t.Errorf("%s: Changes = %t, want %t: from %+v to %+v", name, got, c.changes, from, to)
			}
		}
		v6, v4 := privilegeOf(t, six(`"ipv6": true`), entry), privilegeOf(t, six(``), entry)
		if !v6.Changes(&v4) {
			t.Errorf("Changes = false for %+v to %+v, want ipv6 alone a change", v6, v4)
		}
	})
	t.Run("the allow entries reordered", func(t *testing.T) {
		const entry = `{"hosts": ["lab"], "access": ["github:501"]}`
		lab := func(allow string) string {
			return `"hosts": {"lab": {"egress": {"internet": false, "allow": [` + allow + `]}}}`
		}
		a := `{"to": "10.0.5.0/24", "ports": ["5432"]}`
		b := `{"to": "10.0.6.0/24", "ports": ["443"], "protocol": "udp"}`
		from, to := privilegeOf(t, lab(a+", "+b), entry), privilegeOf(t, lab(b+", "+a), entry)
		if from.Changes(&to) {
			t.Errorf("Changes = true for %+v to %+v, want the same entries in another order to grant nothing more", from, to)
		}
	})
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			to := privilegeOf(t, c.hosts, c.entry)
			if got := from.Changes(&to); got != c.changes {
				t.Errorf("Changes = %t, want %t: from %+v to %+v", got, c.changes, from, to)
			}
		})
	}
}
