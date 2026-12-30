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

// The keys a host's part may hold and the values of its lists, as of the
// current version of the host API, whose document does not show them. A host
// refuses what it does not know, a profile or its whole part, so one that goes raises
// Major and a new one Minor.
func TestTheVersionFitsThePartsKeys(t *testing.T) {
	const file = "testdata/part-keys.txt"
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	version, rest, _ := strings.Cut(string(b), "\n")
	before, now := strings.Fields(rest), partKeys(reflect.TypeFor[hostPart[Container]](), "")
	for key, values := range map[string][]string{
		"network.egress.allow.protocol": Protocol("").Values(), "containers.*.image": shippedImages, "containers.*.architecture": Architecture("").Values(),
	} {
		if !slices.Contains(now, key) {
			t.Errorf("a part has no key %s", key)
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
		t.Fatalf("%s is of version %s: record today's keys with UPDATE_GOLDEN=1 go test ./internal/config -run TestTheVersionFitsThePartsKeys", file, version)
	}
	if err := os.WriteFile(file, []byte(v.String()+"\n"+strings.Join(now, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// partKeys answers the path of each key below at of a value of type t.
func partKeys(t reflect.Type, at string) []string {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice:
		return partKeys(t.Elem(), at)
	case reflect.Map:
		return partKeys(t.Elem(), at+"*.")
	case reflect.Struct:
	default:
		return nil
	}
	var keys []string
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		keys = append(keys, at+name)
		keys = append(keys, partKeys(f.Type, at+name+".")...)
	}
	return keys
}
