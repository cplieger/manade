package config

import (
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/cplieger/manade/internal/hostapi"
)

// The keys a host's section may hold and the values of its lists, as of the
// current version of the host API, whose document does not show them. A host
// refuses what it does not know, so one that goes raises Major and a new one
// Minor.
func TestTheVersionFitsTheSectionsKeys(t *testing.T) {
	const file = "testdata/section-keys.txt"
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	version, rest, _ := strings.Cut(string(b), "\n")
	before, now := strings.Fields(rest), sectionKeys(reflect.TypeFor[docSection](), "")
	for key, values := range map[string][]string{
		"hosts.*.egress.allow.protocol": protocols, "profiles.*.runner_image": shippedImages,
		"profiles.*.docker": dockerModes, "profiles.*.runtime": runtimes,
	} {
		if !slices.Contains(now, key) {
			t.Errorf("a section has no key %s", key)
		}
		for _, v := range values {
			now = append(now, key+"="+v)
		}
	}
	slices.Sort(now)
	gone := slices.DeleteFunc(slices.Clone(before), func(k string) bool { return slices.Contains(now, k) })
	added := slices.DeleteFunc(slices.Clone(now), func(k string) bool { return slices.Contains(before, k) })
	var major, minor int
	if _, err := fmt.Sscanf(version, "%d.%d", &major, &minor); err != nil {
		t.Fatal(err)
	}
	v := hostapi.Version
	if len(gone) > 0 && v.Major == major || len(added) > 0 && v.Major == major && v.Minor == minor {
		t.Fatalf("raise hostapi.Version from %s: keys gone %v, added %v", v, gone, added)
	}
	if version == v.String() {
		return
	}
	if os.Getenv("UPDATE_GOLDEN") == "" {
		t.Fatalf("%s is of version %s: record today's keys with UPDATE_GOLDEN=1 go test ./internal/config -run TestTheVersionFitsTheSectionsKeys", file, version)
	}
	if err := os.WriteFile(file, []byte(v.String()+"\n"+strings.Join(now, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// notSent are the keys that stay with the pool (Sections) or that every host
// refuses.
var notSent = []string{
	"hosts.*.capacity", "hosts.*.accepting", "hosts.*.address", "hosts.*.registry_auth", "hosts.*.egress.ipv6_echo",
	"profiles.*.hosts", "profiles.*.deleting", "profiles.*.retiring",
}

// sectionKeys answers the path of each key below at of a value of type t.
func sectionKeys(t reflect.Type, at string) []string {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice:
		return sectionKeys(t.Elem(), at)
	case reflect.Map:
		return sectionKeys(t.Elem(), at+"*.")
	case reflect.Struct:
	default:
		return nil
	}
	var keys []string
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" || name == "-" || slices.Contains(notSent, at+name) {
			continue
		}
		keys = append(keys, at+name)
		keys = append(keys, sectionKeys(f.Type, at+name+".")...)
	}
	return keys
}
