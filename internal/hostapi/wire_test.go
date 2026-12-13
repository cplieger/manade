package hostapi_test

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/wiregen/v3"
	"github.com/cplieger/manade/internal/hostapi"
)

var wireBodies = []reflect.Type{
	reflect.TypeFor[hostapi.Section](),
	reflect.TypeFor[hostapi.SectionAnswer](),
	reflect.TypeFor[hostapi.Status](),
	reflect.TypeFor[hostapi.RunnerRequest](),
	reflect.TypeFor[hostapi.RunnerAnswer](),
	reflect.TypeFor[hostapi.RunnerList](),
	reflect.TypeFor[hostapi.Event](),
	reflect.TypeFor[hostapi.ProbeReport](),
}

func TestTheWireTypesMeetWiregensRules(t *testing.T) {
	r := wiregen.Registry{Types: []wiregen.Type{
		wiregen.TypeRef[hostapi.Section](),
		wiregen.TypeRef[hostapi.SectionAnswer](),
		wiregen.TypeRef[hostapi.SectionStatus](),
		wiregen.TypeRef[hostapi.SectionRefusal](),
		wiregen.TypeRef[httpwire.EnvelopeField](),
		wiregen.TypeRef[httpwire.EnvelopeRange](),
		wiregen.TypeRef[hostapi.Ceiling](),
		wiregen.TypeRef[hostapi.Status](),
		wiregen.TypeRef[hostapi.LinkStatus](),
		wiregen.TypeRef[hostapi.LinkFailure](),
		wiregen.TypeRef[hostapi.Outward](),
		wiregen.TypeRef[hostapi.HostLimits](),
		wiregen.TypeRef[hostapi.MemoryStatus](),
		wiregen.TypeRef[hostapi.OOMStatus](),
		wiregen.TypeRef[hostapi.DaemonStatus](),
		wiregen.TypeRef[hostapi.DataStatus](),
		wiregen.TypeRef[hostapi.RulesStatus](),
		wiregen.TypeRef[hostapi.DNSStatus](),
		wiregen.TypeRef[hostapi.ProfileStatus](),
		wiregen.TypeRef[hostapi.IPv6Status](),
		wiregen.TypeRef[hostapi.GitHubStatus](),
		wiregen.TypeRef[hostapi.CallLatency](),
		wiregen.TypeRef[hostapi.RunnerRequest](),
		wiregen.TypeRef[hostapi.Agent](),
		wiregen.TypeRef[hostapi.EnvVar](),
		wiregen.TypeRef[hostapi.Limits](),
		wiregen.TypeRef[hostapi.Runner](),
		wiregen.TypeRef[hostapi.Usage](),
		wiregen.TypeRef[hostapi.RunnerAnswer](),
		wiregen.TypeRef[hostapi.RunnerList](),
		wiregen.TypeRef[hostapi.Event](),
		wiregen.TypeRef[hostapi.ProbeReport](),
		wiregen.TypeRef[hostapi.ProbeCheck](),
	}}
	if err := r.Generate(t.Context(), wiregen.WithTSDir(filepath.Join(t.TempDir(), "ts"))); err != nil {
		t.Fatal(err)
	}
}

type ranged interface{ Range() (lo, hi int64) }

func TestEvery64BitFieldIsBounded(t *testing.T) {
	seen := map[reflect.Type]bool{}
	var walk func(path string, typ reflect.Type, tag string)
	walk = func(path string, typ reflect.Type, tag string) {
		for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice {
			typ = typ.Elem()
		}
		switch typ.Kind() {
		case reflect.Int, reflect.Int64, reflect.Uint, reflect.Uint64:
			if !typ.Implements(reflect.TypeFor[ranged]()) && !strings.Contains(tag, ",string") {
				t.Errorf("%s: %s has no Range and no ,string", path, typ)
			}
			if typ.Implements(reflect.TypeFor[ranged]()) && (typ.Kind() == reflect.Uint || typ.Kind() == reflect.Uint64) {
				t.Errorf("%s: %s is unsigned: httpwire takes a Range only on a signed integer type", path, typ)
			}
		case reflect.Struct:
			if seen[typ] || typ.PkgPath() != reflect.TypeFor[hostapi.Status]().PkgPath() {
				return
			}
			seen[typ] = true
			for f := range typ.Fields() {
				if f.IsExported() {
					walk(path+"."+f.Name, f.Type, f.Tag.Get("json"))
				}
			}
		default:
		}
	}
	for _, b := range wireBodies {
		walk(b.Name(), b, "")
	}
}

func TestDurationsCrossAsMilliseconds(t *testing.T) {
	seen := map[reflect.Type]bool{}
	var walk func(typ reflect.Type)
	walk = func(typ reflect.Type) {
		for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice {
			typ = typ.Elem()
		}
		if typ.Kind() != reflect.Struct || seen[typ] || typ.PkgPath() != reflect.TypeFor[hostapi.Status]().PkgPath() {
			return
		}
		seen[typ] = true
		for f := range typ.Fields() {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if strings.HasSuffix(name, "_ns") {
				t.Errorf("%s.%s crosses as %q: durations cross as _ms", typ.Name(), f.Name, name)
			}
			walk(f.Type)
		}
	}
	for _, b := range wireBodies {
		walk(b)
	}
}
