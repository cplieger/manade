package config

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"
)

func definitionOf(t *testing.T, profiles string) []byte {
	t.Helper()
	cfg, err := parseWith(nil, mixed, served(`"github:501": {"default_profile": "p", "write_variable": true}`, profiles))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	pr, ok := cfg.Profile("p")
	if !ok {
		t.Fatal("no profile p")
	}
	return pr.Definition
}

func TestAProfileDefinitionIsItsEntryWithoutAccess(t *testing.T) {
	def := definitionOf(t, `"p": {"cpus": 2, "memory": "1GiB", "access": ["github:501"], "hosts": ["default"]}`)
	var got map[string]any
	if err := json.Unmarshal(def, &got); err != nil {
		t.Fatalf("definition %s: %v", def, err)
	}
	if _, ok := got["access"]; ok {
		t.Errorf("definition %s carries access, which no host section holds", def)
	}
	if got["cpus"] != "2" || got["memory"] != "1GiB" {
		t.Errorf("definition %s, want cpus 2 and memory 1GiB as written", def)
	}
	if hosts, _ := got["hosts"].([]any); len(hosts) != 1 || hosts[0] != "default" {
		t.Errorf("definition %s, want hosts [default]", def)
	}
	if _, ok := got["image"]; ok {
		t.Errorf("definition %s carries a member the entry did not set", def)
	}
}

func TestAProfileDefinitionChangesWithItsRuntimeOnly(t *testing.T) {
	base := definitionOf(t, `"p": {"cpus": 2, "access": ["github:501"]}`)
	t.Run("access", func(t *testing.T) {
		if got := definitionOf(t, `"p": {"cpus": 2, "access": "all"}`); !bytes.Equal(got, base) {
			t.Errorf("definition %s after an access change, want %s", got, base)
		}
	})
	t.Run("runtime", func(t *testing.T) {
		if got := definitionOf(t, `"p": {"cpus": 3, "access": ["github:501"]}`); bytes.Equal(got, base) {
			t.Errorf("definition %s unchanged after cpus changed", got)
		}
	})
}

func TestAProfileDefinitionReadsBackAsTheSameProfile(t *testing.T) {
	entry := `{"cpus": 2, "memory": "1GiB", "max_runners": 3, "tmpfs": [{"path": "/scratch", "size": "64MiB"}], "hosts": ["default"]}`
	parse := func(t *testing.T, entry string) Profile {
		t.Helper()
		cfg, err := parseWith(nil, mixed, served(`"github:501": {"default_profile": "p", "write_variable": true}`, `"p": `+entry))
		if err != nil {
			t.Fatalf("parse %s: %v", entry, err)
		}
		pr, _ := cfg.Profile("p")
		return *pr
	}
	first := parse(t, entry)
	again := parse(t, string(first.Definition))
	if !reflect.DeepEqual(again, first) {
		t.Errorf("the profile read from its definition %s:\n%+v\nwant the profile it came from:\n%+v", first.Definition, again, first)
	}
	if first.MilliCPUs != 2000 || first.Memory != 1<<30 || first.MaxRunners != 3 || !slices.Equal(first.Hosts, []string{"default"}) || len(first.Tmpfs) != 1 {
		t.Errorf("profile = %d mCPU, %d bytes, %d runners, hosts %v, tmpfs %v; want 2000, 1 GiB, 3, [default], one tmpfs", first.MilliCPUs, first.Memory, first.MaxRunners, first.Hosts, first.Tmpfs)
	}
}
