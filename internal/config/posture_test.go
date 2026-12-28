package config

import (
	"cmp"
	"encoding/json/v2"
	"reflect"
	"testing"
)

// postureOf is the posture of the egress whose JSON members are members, an
// allow entry's protocol TCP where it names none.
func postureOf(t *testing.T, members string) Posture {
	t.Helper()
	var e Egress
	if err := json.Unmarshal([]byte("{"+members+"}"), &e); err != nil {
		t.Fatalf("%s: %v", members, err)
	}
	for i := range e.Allow {
		e.Allow[i].Protocol = cmp.Or(e.Allow[i].Protocol, ProtocolTCP)
	}
	return e.Posture()
}

func TestAHostsPosture(t *testing.T) {
	for name, tc := range map[string]struct {
		members string
		want    Posture
	}{
		"default": {``, Posture{}},
		"open":    {`"open": true, "internet": true`, Posture{Open: true, Internet: true}},
		"allow": {
			`"allow": [{"to": "10.0.6.0/24", "ports": ["443"], "protocol": "udp"}, {"to": "10.0.5.0/24", "ports": ["8000-8100", "5432"]}, {"to": "10.0.7.0/24", "ports": ["53"], "protocol": "both"}]`,
			Posture{Allow: []string{"both 10.0.7.0/24 53", "tcp 10.0.5.0/24 5432,8000-8100", "udp 10.0.6.0/24 443"}},
		},
		"ipv6": {
			`"ipv6": true, "block6": ["2001:db8:2::/48", "2001:db8:1::/48"], "allow": [{"to": "fd00:5::/64", "ports": ["443"], "protocol": "both"}]`,
			Posture{Allow: []string{"both fd00:5::/64 443"}, IPv6: true, Block6: []string{"2001:db8:1::/48", "2001:db8:2::/48"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := postureOf(t, tc.members); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("posture = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestNoWiderThan(t *testing.T) {
	host := func(egress string) Posture { return postureOf(t, egress) }
	const (
		a      = `{"to": "10.0.5.0/24", "ports": ["5432"]}`
		b      = `{"to": "10.0.6.0/24", "ports": ["443"], "protocol": "udp"}`
		block  = `"ipv6": true, "block6": ["2001:db8:1::/48", "2001:db8:2::/48"]`
		closed = `"internet": false`
	)
	run := host(closed + `, "allow": [` + a + `]`)
	run6 := host(block)
	for name, c := range map[string]struct {
		run, next Posture
		widens    bool
	}{
		"the same":                       {run, run, false},
		"the entries reordered":          {host(closed + `, "allow": [` + a + `, ` + b + `]`), host(closed + `, "allow": [` + b + `, ` + a + `]`), false},
		"an allow entry added":           {run, host(closed + `, "allow": [` + a + `, ` + b + `]`), true},
		"an allow entry removed":         {run, host(closed), false},
		"an entry replaced by another":   {run, host(closed + `, "allow": [` + b + `]`), true},
		"an entry's ports changed":       {run, host(closed + `, "allow": [{"to": "10.0.5.0/24", "ports": ["5433"]}]`), true},
		"an entry from udp to both":      {host(closed + `, "allow": [` + b + `]`), host(closed + `, "allow": [{"to": "10.0.6.0/24", "ports": ["443"], "protocol": "both"}]`), true},
		"an entry's ports reordered":     {host(closed + `, "allow": [{"to": "10.0.5.0/24", "ports": ["5432", "443"]}]`), host(closed + `, "allow": [{"to": "10.0.5.0/24", "ports": ["443", "5432"]}]`), false},
		"ranges from one port reordered": {host(closed + `, "allow": [{"to": "10.0.5.0/24", "ports": ["8000-8100", "8000-8049"]}]`), host(closed + `, "allow": [{"to": "10.0.5.0/24", "ports": ["8000-8049", "8000-8100"]}]`), false},
		"an entry's protocol changed":    {run, host(closed + `, "allow": [{"to": "10.0.5.0/24", "ports": ["5432"], "protocol": "both"}]`), true},
		"a port range split":             {host(closed + `, "allow": [{"to": "10.0.5.0/24", "ports": ["8000-8100"]}]`), host(closed + `, "allow": [{"to": "10.0.5.0/24", "ports": ["8000-8049", "8050-8100"]}]`), true},
		"the internet turned on":         {run, host(`"internet": true, "allow": [` + a + `]`), true},
		"the internet turned off":        {host(`"internet": true`), host(closed), false},
		"open turned on":                 {host(``), host(`"open": true, "internet": true`), true},
		"open turned off":                {host(`"open": true, "internet": true`), host(``), false},
		"ipv6 turned on":                 {host(``), host(`"ipv6": true`), true},
		"ipv6 turned off":                {run6, host(``), false},
		"a block6 entry removed":         {run6, host(`"ipv6": true, "block6": ["2001:db8:1::/48"]`), true},
		"a block6 entry added":           {run6, host(`"ipv6": true, "block6": ["2001:db8:1::/48", "2001:db8:2::/48", "2001:db8:3::/48"]`), false},
		"the block6 entries reordered":   {run6, host(`"ipv6": true, "block6": ["2001:db8:2::/48", "2001:db8:1::/48"]`), false},
		"a block6 entry replaced":        {run6, host(`"ipv6": true, "block6": ["2001:db8:1::/48", "2001:db8:4::/48"]`), true},
	} {
		t.Run(name, func(t *testing.T) {
			if got := !c.next.NoWiderThan(&c.run); got != c.widens {
				t.Errorf("%+v over %+v widens %t, want %t", c.next, c.run, got, c.widens)
			}
		})
	}
}
