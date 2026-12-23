package config

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/pathinside"
)

// byteUnits are the IEC units a size accepts.
var byteUnits = map[string]int64{
	"B":   1,
	"KiB": 1 << 10,
	"MiB": 1 << 20,
	"GiB": 1 << 30,
	"TiB": 1 << 40,
}

var (
	sizeRe = regexp.MustCompile(`^(\d{1,15})(B|KiB|MiB|GiB|TiB)$`)
	cpusRe = regexp.MustCompile(`^(\d{1,6})(?:\.(\d{1,3}))?$`)
	daysRe = regexp.MustCompile(`^(\d{1,3})d$`)
)

// problemError is a problem without its field path, which problems.add
// records: its wording and the errcode field it words.
type problemError struct {
	rng  *errcode.Range
	text string
	code errcode.Code
}

func (e *problemError) Error() string { return e.text }

// invalid refuses a value by its grammar alone: no operator value appears
// in an error, a log or a status.
func invalid(what string) error {
	return &problemError{text: what, code: errcode.FieldMalformed}
}

// mismatch refuses a value its field's pattern does not match.
func mismatch(what string) error {
	return &problemError{text: what, code: errcode.FieldPattern}
}

// notOneOf refuses a value outside its field's vocabulary.
func notOneOf(what string) error {
	return &problemError{text: what, code: errcode.FieldEnum}
}

// outside refuses a value past a bound, r the bounds when the field counts
// in one of errcode's units.
func outside(what string, r *errcode.Range) error {
	return &problemError{text: what, code: errcode.FieldRange, rng: r}
}

// values is a range of a field's value from lo to hi.
func values(lo, hi int64) *errcode.Range {
	return &errcode.Range{Min: &lo, Max: &hi, Of: errcode.RangeValue}
}

// atLeastOne is a range of at least one of unit.
func atLeastOne(unit errcode.RangeUnit) *errcode.Range {
	return &errcode.Range{Min: new(int64(1)), Of: unit}
}

// parseSize parses an IEC size such as "4GiB". "0" alone is zero, for swap.
func parseSize(raw string) (int64, error) {
	if raw == "0" {
		return 0, nil
	}
	m := sizeRe.FindStringSubmatch(raw)
	if m == nil {
		return 0, invalid("want a whole number with a unit (B, KiB, MiB, GiB or TiB)")
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	unit := byteUnits[m[2]]
	if err != nil || n > math.MaxInt64/unit {
		return 0, outside("size is too large", nil)
	}
	return n * unit, nil
}

// parseCPUs parses a CPU count with up to three decimals into milli-CPUs.
func parseCPUs(raw string) (int64, error) {
	m := cpusRe.FindStringSubmatch(raw)
	if m == nil {
		return 0, invalid("want a CPU count such as 2 or 0.5")
	}
	whole, _ := strconv.ParseInt(m[1], 10, 64)
	frac := m[2] + strings.Repeat("0", 3-len(m[2]))
	milli, _ := strconv.ParseInt(frac, 10, 64)
	if v := whole*1000 + milli; v > 0 {
		return v, nil
	}
	return 0, outside("want more than 0 CPUs", nil)
}

func parseDuration(raw string) (time.Duration, error) {
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, invalid("want a positive duration such as 10m or 2h")
	}
	return d, nil
}

// day is the unit of a retention setting, written as whole days ("90d").
const day = 24 * time.Hour

// days answers a parser of whole days from lo to hi, written "<n>d".
func days(lo, hi int64) func(string) (time.Duration, error) {
	return func(raw string) (time.Duration, error) {
		want := fmt.Sprintf("want whole days from %dd to %dd", lo, hi)
		m := daysRe.FindStringSubmatch(raw)
		if m == nil {
			return 0, invalid(want)
		}
		n, _ := strconv.ParseInt(m[1], 10, 64)
		if n < lo || n > hi {
			return 0, outside(want, values(lo, hi))
		}
		return time.Duration(n) * day, nil
	}
}

func parseBool(raw string) (bool, error) {
	switch raw {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, invalid("want true or false")
}

// positive answers a parser of whole numbers from 1 to hi.
func positive(hi int64) func(string) (int64, error) {
	return func(raw string) (int64, error) {
		want := fmt.Sprintf("want a whole number from 1 to %d", hi)
		n, err := strconv.ParseInt(raw, 10, 64)
		switch {
		case err != nil && !errors.Is(err, strconv.ErrRange):
			return 0, invalid(want)
		case err != nil || n < 1 || n > hi:
			return 0, outside(want, values(1, hi))
		}
		return n, nil
	}
}

func parsePositiveSize(raw string) (int64, error) {
	n, err := parseSize(raw)
	if err == nil && n == 0 {
		return 0, outside("want more than 0", atLeastOne(errcode.RangeBytes))
	}
	return n, err
}

// scalar is a document value a section parser reads as text: a string, a
// number or a boolean as written, "" for null or an absent key, or
// notScalar for an object or a list.
type scalar string

// notScalar is a NUL, which no setting takes: it leaves an object or a list
// to the setting's parser, which refuses it at its own path beside the
// document's other refusals. An error from UnmarshalJSONFrom would fail the
// decode instead, which answers only its first error.
const notScalar scalar = "\x00"

// UnmarshalJSONFrom takes a string, a number or a boolean.
func (s *scalar) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	switch v.Kind() {
	case '"':
		var str string
		if err := json.Unmarshal(v, &str); err != nil {
			return err
		}
		*s = scalar(str)
	case '0', 't', 'f':
		*s = scalar(v)
	case 'n':
	default:
		*s = notScalar
	}
	return nil
}

// boolean is a member the design writes as a JSON boolean: true or false
// as written, "" for null or an absent key, or notBoolean for any other
// value, the same word as a string included, so parseBool refuses it at
// its own path.
type boolean string

// notBoolean is a SOH, which parseBool refuses.
const notBoolean boolean = "\x01"

// UnmarshalJSONFrom takes a JSON boolean.
func (b *boolean) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	switch v.Kind() {
	case 't', 'f':
		*b = boolean(v)
	case 'n':
	default:
		*b = notBoolean
	}
	return nil
}

// MarshalJSONTo writes b as the JSON boolean it was read as, so a profile
// definition reads back as the same profile; notBoolean, which only a
// refused document holds, is written as null.
func (b boolean) MarshalJSONTo(enc *jsontext.Encoder) error {
	if v, err := parseBool(string(b)); err == nil {
		return enc.WriteToken(jsontext.Bool(v))
	}
	return enc.WriteToken(jsontext.Null)
}

// field parses raw, recording a failure under path. An empty raw answers
// T's zero value: the member is unset.
func field[T any, R ~string](p *problems, path string, raw R, parse func(string) (T, error)) T {
	var v T
	switch raw {
	case "":
	case R(notScalar):
		p.add(path, invalid("want a string, a number, true or false"))
	default:
		var err error
		v, err = parse(string(raw))
		p.add(path, err)
	}
	return v
}

// present refuses an empty raw as required, reporting whether it is set.
func present(p *problems, path, raw string) bool {
	if raw == "" {
		p.required(path)
	}
	return raw != ""
}

// need parses raw as field does, refusing it as required when empty.
func need[T any, R ~string](p *problems, path string, raw R, parse func(string) (T, error)) T {
	present(p, path, string(raw))
	return field(p, path, raw, parse)
}

// parseHostPath accepts an absolute path written in its canonical form, the
// only form whose meaning cannot change between this check and Docker's.
func parseHostPath(raw string) (string, error) {
	if !strings.HasPrefix(raw, "/") || !pathinside.IsCanonical(raw) || pathinside.HasDotDot(raw) {
		return "", invalid("want an absolute, clean path")
	}
	return raw, nil
}

// PrivateRanges are the IPv4 destinations a job reaches only through an
// allow entry: RFC 1918, shared address space and link-local, which hold
// every machine's Docker bridges and the cloud metadata address.
var PrivateRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("169.254.0.0/16"), netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
}

// within reports whether p lies wholly inside one of blocks.
func within(p netip.Prefix, blocks []netip.Prefix) bool {
	return slices.ContainsFunc(blocks, func(b netip.Prefix) bool { return b.Bits() <= p.Bits() && b.Contains(p.Addr()) })
}

// parseSubnet accepts a masked IPv4 prefix of /28 or wider that lies wholly
// inside one private range. Any public address in it would route real
// destinations into the job bridge.
func parseSubnet(raw string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(raw)
	if err != nil || !p.Addr().Is4() || p != p.Masked() || p.Bits() < 8 || p.Bits() > 28 || !within(p, PrivateRanges) {
		return netip.Prefix{}, invalid("want a private IPv4 subnet from /8 to /28, such as 172.30.0.0/24")
	}
	return p, nil
}

// parsePrefix accepts an address, read as its own /32 or /128, or a masked
// prefix.
func parsePrefix(raw string) (netip.Prefix, error) {
	if a, err := netip.ParseAddr(raw); err == nil && a.Zone() == "" {
		return netip.PrefixFrom(a, a.BitLen()), nil
	}
	p, err := netip.ParsePrefix(raw)
	if err != nil || p != p.Masked() {
		return netip.Prefix{}, invalid("want an IP address or a prefix such as 10.0.0.0/24")
	}
	return p, nil
}

// problems collects every validation failure at its field path.
type problems struct{ errs FieldErrors }

// add records err, a parser's refusal, at path.
func (p *problems) add(path string, err error) {
	if err != nil {
		p.errs = append(p.errs, refusalOf(path, err))
	}
}

// refusalOf answers err, a parser's refusal, as the refusal at path.
func refusalOf(path string, err error) FieldError {
	pe, ok := errors.AsType[*problemError](err)
	if !ok {
		pe = &problemError{text: "is not a valid value", code: errcode.FieldMalformed}
	}
	return FieldError{Path: path, Code: pe.code, Range: pe.rng, Message: pe.text}
}

// required refuses a member left out or sent as null. A save replaces its
// section whole, so filling such a member in would reset what it held.
func (p *problems) required(path string) {
	p.refuse(path, errcode.FieldRequired, "required")
}

// addf records a refusal at path worded by format, coded malformed: a rule
// no code names.
func (p *problems) addf(path, format string, args ...any) {
	p.refuse(path, errcode.FieldMalformed, format, args...)
}

// refuse records a refusal coded code at path.
func (p *problems) refuse(path string, code errcode.Code, format string, args ...any) {
	p.errs = append(p.errs, FieldError{Path: path, Code: code, Message: fmt.Sprintf(format, args...)})
}

// refuseRange records a range refusal at path with its bounds.
func (p *problems) refuseRange(path string, r *errcode.Range, format string, args ...any) {
	p.errs = append(p.errs, FieldError{Path: path, Code: errcode.FieldRange, Range: r, Message: fmt.Sprintf(format, args...)})
}

// err answers the refusals in the order found, each distinct one once: one
// rule refusing two keys of a table, or one setting twice, is one refusal.
func (p *problems) err() error {
	var out FieldErrors
	seen := make(map[refusalKey][]*errcode.Range, len(p.errs))
	for _, e := range p.errs {
		k := refusalKey{e.Path, e.Message, e.Code}
		if slices.ContainsFunc(seen[k], func(r *errcode.Range) bool { return reflect.DeepEqual(r, e.Range) }) {
			continue
		}
		seen[k] = append(seen[k], e.Range)
		out = append(out, e)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// refusalKey is a refusal less its range.
type refusalKey struct {
	path, message string
	code          errcode.Code
}
