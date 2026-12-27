package config

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
)

// The keys that stay with the pool and never reach a host: ParseSection
// refuses them.
var (
	poolHostKeys    = []string{"capacity", "accepting"}
	poolProfileKeys = []string{"hosts", "deleting", "retiring"}
)

type members = map[string]jsontext.Value

// Sections answers, by host name, the settings of the section each host of cfg
// applies, cut from data, the settings document cfg was parsed from: the
// host's own part, the profiles it serves, images and pool.host_address.
func Sections(data []byte, cfg *Config) (map[string]jsontext.Value, error) {
	var d struct {
		Hosts    map[string]members `json:"hosts"`
		Profiles map[string]members `json:"profiles"`
		Pool     members            `json:"pool"`
		Images   jsontext.Value     `json:"images,omitzero"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, FieldErrors{decodeError(err)}
	}
	for _, h := range d.Hosts {
		drop(h, poolHostKeys)
	}
	for _, p := range d.Profiles {
		drop(p, poolProfileKeys)
	}
	out := make(map[string]jsontext.Value, len(cfg.Hosts))
	for i := range cfg.Hosts {
		name := cfg.Hosts[i].Name
		profiles := map[string]members{}
		for j := range cfg.Profiles {
			if pr := &cfg.Profiles[j]; slices.Contains(pr.Hosts, name) {
				profiles[pr.Name] = d.Profiles[pr.Name]
			}
		}
		sec := map[string]any{"hosts": map[string]members{name: d.Hosts[name]}, "profiles": profiles}
		if d.Images != nil {
			sec["images"] = d.Images
		}
		if a, ok := d.Pool["host_address"]; ok {
			sec["pool"] = members{"host_address": a}
		}
		b, err := json.Marshal(sec, json.Deterministic(true))
		if err != nil {
			return nil, err
		}
		out[name] = b
	}
	return out, nil
}

func drop(m members, keys []string) {
	for _, k := range keys {
		delete(m, k)
	}
}
