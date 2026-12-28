package config

import (
	"encoding/json/v2"
	"math"
	"testing"
	"time"
)

func TestDestinationsAndPortsAsText(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		`{"to": "10.0.0.50", "protocol": "tcp", "ports": ["5432"]}`:                `{"to":"10.0.0.50/32","protocol":"tcp","ports":["5432"]}`,
		`{"to": "192.168.2.0/24", "protocol": "both", "ports": ["8000-8100","9"]}`: `{"to":"192.168.2.0/24","protocol":"both","ports":["8000-8100","9"]}`,
		`{"to": "fd00::1", "protocol": "udp", "ports": ["53-53"]}`:                 `{"to":"fd00::1/128","protocol":"udp","ports":["53"]}`,
	} {
		var a Allow
		if err := json.Unmarshal([]byte(in), &a); err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		if b, err := json.Marshal(&a); err != nil || string(b) != want {
			t.Errorf("%s reads back as %s, %v; want %s", in, b, err, want)
		}
	}
	for _, in := range []string{
		`{"to": "db.lan"}`, `{"to": "10.0.0.1/24"}`, `{"to": "fe80::1%eth0"}`, `{"to": ""}`, `{"to": 7}`,
		`{"ports": ["0"]}`, `{"ports": ["65536"]}`, `{"ports": ["9-8"]}`, `{"ports": ["8-"]}`, `{"ports": ["http"]}`, `{"ports": [""]}`,
	} {
		var a Allow
		if err := json.Unmarshal([]byte(in), &a); err == nil {
			t.Errorf("%s = %+v, want an error", in, a)
		}
	}
}

// A stored number far past every limit is a finding and never a duration that
// wrapped into the past.
func TestDurationsDoNotWrap(t *testing.T) {
	t.Parallel()
	if d := Millis(math.MaxInt64).Duration(); d < 290*365*24*time.Hour {
		t.Errorf("Millis = %v", d)
	}
	if d := Days(math.MaxInt64).Duration(); d < 290*365*24*time.Hour {
		t.Errorf("Days = %v", d)
	}
	if MillisOf(90*time.Second).Duration() != 90*time.Second || Days(2).Duration() != 48*time.Hour {
		t.Error("a usual duration changed")
	}
}

func TestSettingsAsJSONAndBack(t *testing.T) {
	t.Parallel()
	s := changed(func(h *Host, p *Profile) {
		h.Subnet = pfx("10.200.0.0/24")
		h.Egress = Egress{IPv6: true, Block6: pfxs("2001:db8:1::/48"), Allow: []Allow{open("10.0.0.50", 5432, 5433)}}
		p.Mounts = []Mount{{Source: "/srv", Target: "/s", ReadOnly: true}}
	})
	b, err := json.Marshal(s, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	var back Settings
	if err := json.Unmarshal(b, &back, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	again, err := json.Marshal(&back, json.Deterministic(true))
	if err != nil || string(again) != string(b) {
		t.Errorf("settings change on the way:\n%s\n%s\n%v", b, again, err)
	}
	checkFindings(t, Check(&back, nil), "")
	for _, h := range back.Hosts {
		if h.Subnet != pfx("10.200.0.0/24") || h.Room.Memory != 8<<30 {
			t.Errorf("host = %+v", h)
		}
	}
}
