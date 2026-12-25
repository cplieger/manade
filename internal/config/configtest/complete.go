// Package configtest completes settings fixtures, so a test names only the
// members it tests.
package configtest

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
)

// Document answers settings document d with each member a save must send
// and d leaves out set to its value in first, a document naming every such
// member (config.FirstStart). A d that is not one JSON object with no
// repeated name is answered as it is, for the decoder to refuse.
func Document(first string, d []byte) []byte { return complete(first, d, false) }

// Section answers host section d completed as Document does. A section
// carries no pool, queue or history, no host drain and no profile's hosts or
// access, so none is filled.
func Section(first string, d []byte) []byte { return complete(first, d, true) }

func complete(firstDoc string, d []byte, section bool) []byte {
	var doc, first map[string]any
	if jsonv2.Unmarshal(d, &doc) != nil || doc == nil {
		return d
	}
	if err := json.Unmarshal([]byte(firstDoc), &first); err != nil {
		panic("configtest: the first document: " + err.Error())
	}
	sections := []string{"images"}
	if !section {
		sections = append(sections, "pool", "queue", "history")
	}
	for _, name := range sections {
		fill(doc, name, first[name])
	}
	host := object(object(first["hosts"])["default"])
	profile := object(object(first["profiles"])["default"])
	if section {
		delete(host, "accepting")
		delete(profile, "hosts")
		delete(profile, "access")
	}
	for _, h := range object(doc["hosts"]) {
		if h := object(h); h != nil {
			completeHost(h, host)
		}
	}
	for _, p := range object(doc["profiles"]) {
		if p := object(p); p != nil {
			completeProfile(p, profile)
		}
	}
	b, err := json.Marshal(doc)
	if err != nil {
		panic("configtest: " + err.Error())
	}
	return b
}

func object(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// fill sets each member of want that the object at m[key] leaves out,
// creating the object when m has no key.
func fill(m map[string]any, key string, want any) {
	if _, set := m[key]; !set {
		m[key] = map[string]any{}
	}
	have := object(m[key])
	if have == nil {
		return
	}
	for k, v := range object(want) {
		if _, set := have[k]; !set {
			have[k] = v
		}
	}
}

func completeHost(h, first map[string]any) {
	for k, v := range first {
		if k == "egress" {
			fill(h, k, v)
		} else if _, set := h[k]; !set {
			h[k] = v
		}
	}
	allow, _ := object(h["egress"])["allow"].([]any)
	for _, a := range allow {
		if a := object(a); a != nil && a["protocol"] == nil {
			a["protocol"] = "tcp"
		}
	}
}

func completeProfile(p, first map[string]any) {
	_, image := p["image"]
	for k, v := range first {
		if _, set := p[k]; !set && (k != "runner_image" || !image) {
			p[k] = v
		}
	}
	mounts, _ := p["mounts"].([]any)
	for _, m := range mounts {
		if m := object(m); m != nil && m["read_only"] == nil {
			m["read_only"] = false
		}
	}
}
