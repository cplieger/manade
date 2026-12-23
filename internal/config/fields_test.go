package config

import (
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/cplieger/go/errcode"
)

// checkFields asserts every refusal err holds is an errcode.Field that passes
// Valid, its Range set on a range refusal alone.
func checkFields(t *testing.T, err error) {
	t.Helper()
	fe, ok := errors.AsType[FieldErrors](err)
	if !ok {
		return
	}
	for _, e := range fe {
		if !e.Valid() {
			t.Errorf("refusal %+v is not a valid errcode.Field", e)
		}
	}
}

// onlyRefusal answers err's one refusal, failing unless it holds one.
func onlyRefusal(t *testing.T, err error) FieldError {
	t.Helper()
	checkFields(t, err)
	fe, ok := errors.AsType[FieldErrors](err)
	if !ok || len(fe) != 1 {
		t.Fatalf("err = %v, want one refusal", err)
	}
	return fe[0]
}

// A refusal is the errcode.FieldErrors a save answers: errors.As finds each
// refused field, in order, under the operator's wording.
func TestARefusalUnwrapsToItsFields(t *testing.T) {
	t.Parallel()
	err := buildFixture(&Config{}, []byte(object(jsonScopes, `"history": {"runs": "401d"}`,
		`"hosts": {"nas": {"dns": ["nope"]}}`, jsonProfile(`"hosts": ["nas"]`))), nil, Facts{})
	want := errcode.FieldErrors{
		{Path: "history.runs", Code: errcode.FieldRange, Range: &errcode.Range{Min: new(int64(7)), Max: new(int64(400)), Of: errcode.RangeValue}},
		{Path: "hosts[nas].dns[0]", Code: errcode.FieldMalformed},
	}
	if fields, ok := errors.AsType[errcode.FieldErrors](err); !ok || !reflect.DeepEqual(fields, want) {
		t.Errorf("errors.As found %+v, want %+v", fields, want)
	}
}

// Each refusal carries errcode's code for its class, and a range refusal the
// bounds it broke.
func TestEachRefusalIsAnErrcodeField(t *testing.T) {
	for _, tc := range []struct {
		name, doc, path string
		code            errcode.Code
		rng             *errcode.Range
	}{
		{
			"daysOutside", `{"history": {"runs": "401d"}}`, "history.runs", errcode.FieldRange,
			&errcode.Range{Min: new(int64(7)), Max: new(int64(400)), Of: errcode.RangeValue},
		},
		{"daysMalformed", `{"history": {"runs": "ninety"}}`, "history.runs", errcode.FieldMalformed, nil},
		{
			"countOutside", `{"profiles": {"p": {"pids": 0}}}`, "profiles[p].pids", errcode.FieldRange,
			&errcode.Range{Min: new(int64(1)), Max: new(int64(1 << 22)), Of: errcode.RangeValue},
		},
		{
			"portOutside", `{"hosts": {"default": {"egress": {"allow": [{"to": "10.0.0.1", "protocol": "tcp", "ports": [70000]}]}}}}`,
			"hosts[default].egress.allow[0].ports[0]", errcode.FieldRange,
			&errcode.Range{Min: new(int64(1)), Max: new(int64(65535)), Of: errcode.RangeValue},
		},
		{
			"imageTooLong", `{"profiles": {"p": {"image": "` + strings.Repeat("a", 513) + `"}}}`, "profiles[p].image", errcode.FieldRange,
			&errcode.Range{Max: new(int64(512)), Of: errcode.RangeCharacters},
		},
		{"vocabulary", `{"profiles": {"p": {"runtime": "kata"}}}`, "profiles[p].runtime", errcode.FieldEnum, nil},
		{"namesNoHost", `{"profiles": {"p": {"hosts": ["nas"]}}}`, "profiles[p].hosts[0]", errcode.FieldEnum, nil},
		{"repeat", `{"profiles": {"p": {"hosts": ["default", "default"]}}}`, "profiles[p].hosts[1]", errcode.FieldDuplicate, nil},
		{"poolName", `{"pool": {"name": "Pool"}}`, "pool.name", errcode.FieldPattern, nil},
		{"profileName", `{"profiles": {"p": {}, "a.b": {}}}`, "profiles", errcode.FieldPattern, nil},
		{
			"noProfileLeft", `{"profiles": {"a.b": {}}}`, "profiles", errcode.FieldRange,
			&errcode.Range{Min: new(int64(1)), Of: errcode.RangeItems},
		},
		{"refusedMember", `{"hosts": {"default": {"registry_auth": "x"}}}`, "hosts[default].registry_auth", errcode.FieldUnknown, nil},
		{"oneOfTwo", `{"profiles": {"p": {"image": "ghcr.io/a/b", "runner_image": "base"}}}`, "profiles[p].image", errcode.FieldUnion, nil},
		{
			"noResolver", `{"hosts": {"default": {"dns": []}}}`, "hosts[default].dns", errcode.FieldRange,
			&errcode.Range{Min: new(int64(1)), Of: errcode.RangeItems},
		},
		{
			"required", `{"hosts": {"default": {"egress": {"allow": [{"protocol": "tcp", "ports": [53]}]}}}}`,
			"hosts[default].egress.allow[0].to", errcode.FieldRequired, nil,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := buildFixture(&Config{}, []byte(tc.doc), nil, Facts{})
			checkFields(t, err)
			fe, _ := errors.AsType[FieldErrors](err)
			var got *FieldError
			for i := range fe {
				if fe[i].Path == tc.path {
					got = &fe[i]
				}
			}
			switch {
			case got == nil:
				t.Fatalf("err = %v, want a refusal at %s", err, tc.path)
			case got.Code != tc.code:
				t.Errorf("code = %q, want %q", got.Code, tc.code)
			case (got.Range == nil) != (tc.rng == nil):
				t.Errorf("range = %+v, want %+v", got.Range, tc.rng)
			case tc.rng != nil && !sameRange(*got.Range, *tc.rng):
				t.Errorf("range = %s, want %s", rangeText(*got.Range), rangeText(*tc.rng))
			}
		})
	}
}

func sameRange(a, b errcode.Range) bool {
	eq := func(x, y *int64) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	return a.Of == b.Of && eq(a.Min, b.Min) && eq(a.Max, b.Max)
}

func rangeText(r errcode.Range) string {
	n := func(p *int64) string {
		if p == nil {
			return "-"
		}
		return strconv.FormatInt(*p, 10)
	}
	return "[" + n(r.Min) + ", " + n(r.Max) + "] " + string(r.Of)
}

// The JSON input rule: a document and a host's delivered section decode
// through jsonx.Unmarshal at DefaultLimits with RefuseUnknownFields, each
// refusal one field and nothing parsed.
func TestTheJSONInputRule(t *testing.T) {
	deep := `{"pool": ` + strings.Repeat("[", 64) + strings.Repeat("]", 64) + `}`
	many := `{"hosts": {"default": {"dns": [` + strings.TrimSuffix(strings.Repeat(`"1.1.1.1",`, 100_001), ",") + `]}}}`
	for _, tc := range []struct {
		name, doc, path string
		code            errcode.Code
	}{
		{"invalidUTF8", "{\"pool\": {\"name\": \"a\xffb\"}}", "pool.name", errcode.FieldMalformed},
		{"loneSurrogate", `{"pool": {"name": "a\ud800b"}}`, "pool.name", errcode.FieldMalformed},
		{"trailingData", `{} {}`, documentPath, errcode.FieldMalformed},
		{"unknownMember", `{"pool": {"owner": "x"}}`, "pool", errcode.FieldUnknown},
		{"unknownTopLevel", `{"orchestrator": "x"}`, documentPath, errcode.FieldUnknown},
		{"tooManyElements", many, documentPath, errcode.FieldRange},
		{"tooDeep", deep, documentPath, errcode.FieldRange},
		{"repeatedMember", `{"hosts": {"default": {"egress": {}, "egress": {}}}}`, "hosts[default]", errcode.FieldDuplicate},
		{"repeatedFolded", `{"hosts": {"default": {"egress": {}, "Egress": {}}}}`, "hosts[default]", errcode.FieldDuplicate},
		{"notAnObject", `[1]`, documentPath, errcode.FieldMalformed},
		{"wrongKind", `{"hosts": {"default": {"dns": "1.1.1.1"}}}`, "hosts[default].dns", errcode.FieldMalformed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := Parse([]byte(tc.doc), nil, Facts{})
			if cfg != nil {
				t.Errorf("cfg = %+v, want none", cfg)
			}
			fe := onlyRefusal(t, err)
			if fe.Path != tc.path || fe.Code != tc.code {
				t.Errorf("refusal = %+v, want %s at %s", fe, tc.code, tc.path)
			}
		})
	}
	t.Run("scalarKind", func(t *testing.T) {
		err := buildFixture(&Config{}, []byte(`{"profiles": {"p": {"cpus": {"n": 1}}}}`), nil, Facts{})
		checkFields(t, err)
		if fe := refusal(t, err, "profiles[p].cpus"); fe.Code != errcode.FieldMalformed {
			t.Errorf("refusal = %+v, want malformed", fe)
		}
	})
	t.Run("aSectionUnderTheSameRule", func(t *testing.T) {
		for _, d := range []string{"{\"hosts\": {\"nas\": {\"dns\": [\"a\xff\"]}}}", `{"hosts": {"nas": {}}} x`, `{"hosts": {"nas": {"egress": {}, "Egress": {}}}}`, `{"hosts": {"nas": {"cpus": 1}}}`} {
			cfg, err := ParseSection(nasSelf(), []byte(d))
			if cfg != nil {
				t.Errorf("cfg = %+v, want none", cfg)
			}
			onlyRefusal(t, err)
		}
	})
	t.Run("mapKeysComparedExactly", func(t *testing.T) {
		err := buildFixture(&Config{}, []byte(`{"hosts": {"nas": {}, "NAS": {}}}`), nil, Facts{})
		checkFields(t, err)
		fe, _ := errors.AsType[FieldErrors](err)
		var named bool
		for _, e := range fe {
			if e.Path == hostsTable && e.Code == errcode.FieldPattern {
				named = true
			}
			if e.Code == errcode.FieldDuplicate {
				t.Errorf("refusal %+v: nas and NAS are two keys", e)
			}
		}
		if !named {
			t.Errorf("err = %v, want NAS refused by the host-name rule", err)
		}
	})
}
