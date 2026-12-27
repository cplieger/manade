package config

import (
	"encoding/json/jsontext"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const twoMachines = `{
	"pool": {"name": "ci", "host_address": "192.0.2.1:7465"},
	"queue": {"head_reserve_after": "5m"},
	"images": {"refresh": "2h"},
	"scopes": [{"repo": "acme/app", "default_profile": "small"}],
	"hosts": {
		"default": {"capacity": {"cpus": 4, "memory": "8GiB"}, "accepting": false, "dns": ["9.9.9.9"]},
		"nas": {"egress": {"internet": true, "allow": [{"to": "10.0.0.50", "ports": [5432, "8000-8100"]}]}, "network": {"subnet": "172.30.0.0/24"}}
	},
	"profiles": {
		"small": {"scopes": ["acme/app"], "cpus": 1.5, "memory": "2GiB"},
		"both": {"scopes": ["acme/app"], "hosts": ["nas", "default"], "cpus": 2, "memory": "2GiB"},
		"large": {"scopes": ["acme/app"], "hosts": ["nas"], "cpus": 4, "memory": "8GiB"}
	}
}`

// Each host's section is what that host parses into the very host and
// profiles the pool counts with, less what is the pool's alone.
func TestEachHostParsesItsSection(t *testing.T) {
	cfg, err := Parse([]byte(twoMachines), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	secs, err := Sections([]byte(twoMachines), cfg)
	if err != nil || len(secs) != 2 {
		t.Fatalf("Sections = %d, %v; want one for each host", len(secs), err)
	}
	for name, profiles := range map[string][]string{"default": {"both", "small"}, "nas": {"both", "large"}} {
		t.Run(name, func(t *testing.T) {
			got, err := ParseSection(&Self{Name: name, Ceiling: Ceiling{Private: PrivateRanges}}, secs[name])
			if err != nil {
				t.Fatalf("the host refuses its section %s: %v", secs[name], err)
			}
			want, _ := cfg.Host(name)
			h := *want
			h.Capacity, h.Accepting = got.Hosts[0].Capacity, got.Hosts[0].Accepting
			if !reflect.DeepEqual(got.Hosts[0], h) {
				t.Errorf("host = %+v\nwant %+v", got.Hosts[0], h)
			}
			if got.HostAddress != cfg.HostAddress {
				t.Errorf("host address = %q, want %q", got.HostAddress, cfg.HostAddress)
			}
			var names []string
			for i := range got.Profiles {
				pr := got.Profiles[i]
				names = append(names, pr.Name)
				w, _ := cfg.Profile(pr.Name)
				full := *w
				full.Hosts = pr.Hosts
				if !reflect.DeepEqual(pr, full) {
					t.Errorf("profile = %+v\nwant %+v", pr, full)
				}
			}
			if !slices.Equal(names, profiles) {
				t.Errorf("profiles %v, want %v", names, profiles)
			}
		})
	}
}

// What is the pool's alone changes no section, so no host is sent one for it.
func TestThePoolsOwnSettingsChangeNoSection(t *testing.T) {
	of := func(doc string) map[string]jsontext.Value {
		cfg, err := Parse([]byte(doc), nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		secs, err := Sections([]byte(doc), cfg)
		if err != nil {
			t.Fatal(err)
		}
		return secs
	}
	was := of(twoMachines)
	for from, to := range map[string]string{
		`"cpus": 4, "memory": "8GiB"}, "accepting": false`: `"cpus": 8, "memory": "9GiB"}, "accepting": true`,
		`["nas", "default"]`: `["default", "nas"]`,
		`"5m"`:               `"9m"`,
		`"name": "ci"`:       `"name": "other"`,
	} {
		if !strings.Contains(twoMachines, from) {
			t.Fatalf("the document lacks %s", from)
		}
		if now := of(strings.Replace(twoMachines, from, to, 1)); !reflect.DeepEqual(now, was) {
			t.Errorf("%s to %s changed a section:\n%s\nwas\n%s", from, to, now, was)
		}
	}
	if now := of(strings.Replace(twoMachines, `"2h"`, `"3h"`, 1)); reflect.DeepEqual(now["default"], was["default"]) || reflect.DeepEqual(now["nas"], was["nas"]) {
		t.Error("images.refresh changed no section")
	}
}
