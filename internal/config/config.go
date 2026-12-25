// Package config is manade's settings model: the one parser that turns a
// settings document (JSON) into the validated model or field errors by
// path, for every write path and for a host's own check, and each role's
// environment. Every environment read happens here.
//
// The parser validates everything a document states on its own and reports every
// failure at its field path. Checks that need a host's own facts (its cgroup
// limits, its filesystems, its routes) belong to the host.
package config

import (
	"bytes"
	"cmp"
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/jsonx/v2"
	"github.com/cplieger/manade/internal/forge"
)

// Config is the validated configuration. Hosts and Profiles are sorted by
// name.
type Config struct {
	// Self is set on a runner host only.
	Self *Self
	// ceilings are the hosts' ceilings the rules check against, by name.
	ceilings map[string]*Ceiling
	// HostAddress is pool.host_address, the address hosts on other
	// machines dial; a section carries it as an enrolled host's newest.
	HostAddress string
	// PoolName is the GitHub session owner and the runner names' prefix.
	PoolName string
	// RunnerVariable names the repository or organization variable that
	// routes a scope's jobs to its default profile, in upper case: GitHub
	// holds a variable's name so and matches it in any case.
	RunnerVariable string
	Scopes         []Scope
	// Repositories are the served repositories, sorted by identity.
	Repositories     []Repository
	Hosts            []Host
	Profiles         []Profile
	History          History
	HeadReserveAfter time.Duration
}

// History is how long the run history keeps its rows: Runs for run rows,
// Evidence for a failed run's log tail and diagnostics archive.
type History struct {
	Runs, Evidence time.Duration
}

// Host answers the host named name.
func (c *Config) Host(name string) (*Host, bool) {
	for i := range c.Hosts {
		if c.Hosts[i].Name == name {
			return &c.Hosts[i], true
		}
	}
	return nil, false
}

// Profile answers the profile named name.
func (c *Config) Profile(name string) (*Profile, bool) {
	for i := range c.Profiles {
		if c.Profiles[i].Name == name {
			return &c.Profiles[i], true
		}
	}
	return nil, false
}

// Repository answers the served repository id.
func (c *Config) Repository(id forge.ID) (*Repository, bool) {
	for i := range c.Repositories {
		if c.Repositories[i].ID == id {
			return &c.Repositories[i], true
		}
	}
	return nil, false
}

// FieldError is one refusal: the errcode.Field an API client reads, its Path
// such as "hosts[nas].egress.allow[0].to" or documentPath for the document
// itself, and Message, its wording for the operator. Message names settings
// and positions only, never a value, key or name the operator chose, so it
// may reach a log.
type FieldError struct {
	errcode.Field
	Message string
}

// documentPath is the path of a refusal of the whole document, the one
// member every document has.
const documentPath = "settings"

// FieldErrors is every refusal of one document, in the order found. Its text
// is a count, as errcode.FieldErrors' is, since a path can hold a key the
// operator chose.
type FieldErrors []FieldError

func (fe FieldErrors) Error() string {
	if len(fe) == 1 {
		return "config: 1 field refused"
	}
	return "config: " + strconv.Itoa(len(fe)) + " fields refused"
}

// Unwrap answers the refused fields as the errcode.FieldErrors a save
// answers, so errors.As finds them under the operator's wording.
func (fe FieldErrors) Unwrap() error {
	fields := make(errcode.FieldErrors, len(fe))
	for i, e := range fe {
		fields[i] = e.Field
	}
	return fields
}

// Facts is the product state a document is checked against.
type Facts struct {
	// Ceilings holds the ceiling each host last reported, by name; a host
	// with none is checked by the model alone.
	Ceilings map[string]*Ceiling
	// Inventory holds what the accounts' passes read of each repository.
	Inventory Inventory
}

// Parse validates settings document data into the model, answering
// FieldErrors on a refusal. prev and facts are build's.
func Parse(data []byte, prev *Config, facts Facts) (*Config, error) {
	cfg := &Config{}
	if err := build(cfg, data, prev, facts); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Committed answers the model of a settings document the store committed,
// for a derive. It applies the document's own rules and none that reads the
// document it replaced or the product state, so a fact read after the
// commit (a repository turned public, a host's narrower ceiling) never
// refuses it, and a catch-up derives what the save's own derive did.
func Committed(data []byte) (*Config, error) {
	return Parse(data, nil, Facts{})
}

// build validates settings document data into cfg, which holds the
// environment's settings. prev is the model a parse answered for the
// document data replaces, or nil for a first document; the rules on a
// profile being deleted and on a retiring default profile read it. The rules between settings run once every
// setting has passed its own rule.
func build(cfg *Config, data []byte, prev *Config, facts Facts) error {
	var d document
	if err := decode(data, &d, documentKeys); err != nil {
		return err
	}
	var p problems
	cfg.ceilings = facts.Ceilings
	d.apply(cfg, &p)
	if err := p.err(); err != nil {
		return err
	}
	cfg.check(&p)
	cfg.checkAccess(&p)
	cfg.checkServed(prev, facts.Inventory, &p)
	if prev != nil {
		cfg.checkDeleting(prev, &p)
	}
	return p.err()
}

// decode decodes data into v under the shared JSON input rule, answering a
// refusal as FieldErrors holding its one field, whose path follows keys, the
// parse's key rule.
func decode(data []byte, v any, keys keyRule) error {
	lim := jsonx.DefaultLimits()
	lim.RefuseUnknownFields = true
	if err := jsonx.Unmarshal(data, v, lim); err != nil {
		return FieldErrors{decodeError(reflect.TypeOf(v), keys, data, err)}
	}
	return nil
}

// decodeError answers a document of type schema that did not decode as its
// one refusal, the first the decoder reports. The decoder's own text quotes
// the input, so only its class is kept.
func decodeError(schema reflect.Type, keys keyRule, data []byte, err error) FieldError {
	if le, ok := errors.AsType[*jsonx.LimitError](err); ok {
		return limitRefusal(le)
	}
	if oe, ok := errors.AsType[*jsonx.OffsetError](err); ok {
		return offsetRefusal(schema, keys, data, oe)
	}
	if te, ok := errors.AsType[*jsonv1.UnmarshalTypeError](err); ok && te.Type != nil {
		return typeRefusal(schema, keys, data, te)
	}
	return FieldError{Path: documentPath, Code: errcode.FieldMalformed, Message: "want one JSON object"}
}

// limitRefusal answers a bound jsonx.DefaultLimits sets, passed.
func limitRefusal(le *jsonx.LimitError) FieldError {
	most := int64(le.Limit)
	switch le.Kind {
	case jsonx.KindBytes:
		return FieldError{Path: documentPath, Code: errcode.FieldRange, Range: &errcode.Range{Max: &most, Of: errcode.RangeBytes}, Message: "passes the document's size bound"}
	case jsonx.KindElements:
		return FieldError{Path: documentPath, Code: errcode.FieldRange, Range: &errcode.Range{Max: &most, Of: errcode.RangeItems}, Message: "holds more values than a document may"}
	}
	return FieldError{Path: documentPath, Code: errcode.FieldRange, Message: "nests deeper than a document may"}
}

// offsetRefusal answers a refusal at a byte of data. An unknown or repeated
// member is reported at the object holding it.
func offsetRefusal(schema reflect.Type, keys keyRule, data []byte, oe *jsonx.OffsetError) FieldError {
	ptr, in := pointerAt(data, oe.Offset)
	code, msg := errcode.FieldMalformed, "want one JSON object: the document is not valid JSON"
	switch {
	case errors.Is(oe, jsonx.ErrUnknownField):
		ptr, code, msg = ptr.Parent(), errcode.FieldUnknown, "holds an unknown key"
	case errors.Is(oe, jsonx.ErrDuplicateKey):
		ptr, code, msg = ptr.Parent(), errcode.FieldDuplicate, "repeats a key"
	case errors.Is(oe, jsonx.ErrInvalidUTF8):
		msg = "want valid Unicode text"
	case errors.Is(oe, jsonx.ErrTrailingData):
		ptr, msg = "", "want one JSON object"
	}
	path, refused := pointerPath(schema, keys, ptr, in)
	switch {
	case refused != nil:
		return refusalOf(cmp.Or(path, documentPath), refused)
	case path == "" && code == errcode.FieldUnknown:
		msg = "the document holds an unknown key"
	}
	return FieldError{Path: cmp.Or(path, documentPath), Code: code, Message: msg}
}

// typeRefusal answers a value of another kind than its field's. jsonx
// decodes through encoding/json's Decoder, whose te.Offset counts from the
// value it decodes, after the whitespace before the document, and ends after
// a scalar or just after a container's opening token.
func typeRefusal(schema reflect.Type, keys keyRule, data []byte, te *jsonv1.UnmarshalTypeError) FieldError {
	lead := len(data) - len(bytes.TrimLeft(data, " \t\r\n"))
	ptr, in := pointerAt(data, lead+int(te.Offset)-1)
	path, refused := pointerPath(schema, keys, ptr, in)
	if refused != nil {
		return refusalOf(cmp.Or(path, documentPath), refused)
	}
	t := te.Type
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	msg := "want a string"
	switch t.Kind() {
	case reflect.Struct, reflect.Map:
		msg = "want an object"
	case reflect.Slice:
		msg = "want a list"
	}
	return FieldError{Path: cmp.Or(path, documentPath), Code: errcode.FieldMalformed, Message: msg}
}

// pointerAt answers the pointer to the token of data that holds byte at, an
// offset the decoder reported within a token (one between tokens reads the
// next token), and the kind of each container its tokens are read in, '{' or
// '[' by depth. Where data cannot be read up to at, the token that fails is
// named by the member whose value it is, or else by its container: the
// document reads no further, so no position after the last token read is its
// own.
func pointerAt(data []byte, at int) (jsontext.Pointer, []jsontext.Kind) {
	dec := jsontext.NewDecoder(bytes.NewReader(data), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	var err error
	for err == nil && dec.InputOffset() <= int64(at) {
		_, err = dec.ReadToken()
	}
	depth := dec.StackDepth()
	in := make([]jsontext.Kind, depth)
	for i := range in {
		in[i], _ = dec.StackIndex(i + 1)
	}
	ptr := dec.StackPointer()
	// An object's count holds its names and values, so an odd one has a
	// name awaiting its value.
	if kind, n := dec.StackIndex(depth); err != nil && depth > 0 && n > 0 && (kind == '[' || n%2 == 0) {
		ptr = ptr.Parent()
	}
	return ptr, in
}

// pointerPath answers a JSON pointer into a document of type schema, whose
// tokens are read in containers of the kinds in, as a field path from the
// schema's own member names and list indices. It ends at the first token the
// schema does not model, so a key the operator chose under a value of
// another shape never reaches it. Where the pointer passes a key keys
// refuses, or a container of another kind than its member's, it also answers
// that refusal, the document's own at the path: the decoder's under it names
// no setting.
func pointerPath(schema reflect.Type, keys keyRule, ptr jsontext.Pointer, in []jsontext.Kind) (string, error) {
	var b strings.Builder
	t, member := schema, ""
	for tok := range ptr.Tokens() {
		next, name, err := pathStep(t, keys, member, tok, in[0], &b)
		if next == nil || err != nil {
			return b.String(), err
		}
		t, member, in = next, name, in[1:]
	}
	return b.String(), nil
}

// pathStep writes tok, read in a container of kind in, onto b and answers the
// type and member name it reaches. A nil type ends the path: t models
// nothing under tok, or tok's refusal is the answer.
func pathStep(t reflect.Type, keys keyRule, member, tok string, in jsontext.Kind, b *strings.Builder) (reflect.Type, string, error) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch {
	case t == rawValue:
	case t.Kind() == reflect.Interface && in == '[':
		// A setting of any shape holding a list: its entries are the
		// document's positions, and nothing under one is modelled.
		b.WriteString("[" + tok + "]")
	case t.Kind() == reflect.Slice && in != '[':
		return nil, "", invalid("want a list")
	case t.Kind() == reflect.Slice:
		b.WriteString("[" + tok + "]")
		return t.Elem(), "", nil
	case (t.Kind() == reflect.Map || t.Kind() == reflect.Struct) && in != '{':
		return nil, "", invalid("want an object")
	case t.Kind() == reflect.Map:
		return entryStep(t, keys, member, tok, b)
	case t.Kind() == reflect.Struct:
		return memberStep(t, tok, b)
	}
	return nil, "", nil
}

// entryStep is pathStep for a key of map t, the document's member named
// member: a table's entry, or the key's refusal under keys.
func entryStep(t reflect.Type, keys keyRule, member, tok string, b *strings.Builder) (reflect.Type, string, error) {
	if _, isTable := tableKeys[member]; !isTable {
		return nil, "", nil
	}
	if err := keys(member, tok); err != nil {
		return nil, "", err
	}
	b.WriteString("[" + tok + "]")
	return t.Elem(), "", nil
}

// memberStep is pathStep for a member of struct t.
func memberStep(t reflect.Type, tok string, b *strings.Builder) (reflect.Type, string, error) {
	name, f, ok := jsonMember(t, tok)
	if !ok {
		return nil, "", nil
	}
	if b.Len() > 0 {
		b.WriteByte('.')
	}
	b.WriteString(name)
	return f.Type, name, nil
}

// rawValue is a member the document keeps as raw JSON: its path ends there.
var rawValue = reflect.TypeFor[jsontext.Value]()

// jsonMember answers the declared name and the field of struct t that JSON
// member name decodes into: the member of that exact name, else one equal to
// it under case folding, as encoding/json matches the plain json tags the
// document's structs use.
func jsonMember(t reflect.Type, name string) (string, reflect.StructField, bool) {
	var folded reflect.StructField
	declared := ""
	for f := range t.Fields() {
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch {
		case !f.IsExported():
		case tag == name:
			return tag, f, true
		case declared == "" && strings.EqualFold(tag, name):
			declared, folded = tag, f
		}
	}
	return declared, folded, declared != ""
}

// tableKeys gives each of the document's maps the rule its keys follow.
var tableKeys = map[string]func(string) error{
	hostsTable: CheckHostName, profilesTable: checkProfileName, repositoriesTable: checkRepositoryKey,
}

// keyRule answers the refusal of key in the table named table, one of
// tableKeys', or nil when the table takes it: the rule of one parse, which
// the parser and the decode's refusal path share.
type keyRule func(table, key string) error

// documentKeys is the settings document's key rule: each table's in
// tableKeys.
func documentKeys(table, key string) error { return tableKeys[table](key) }

// entries answers the keys of the document's table m that keys takes,
// sorted, refusing the others at the table. Every refusal of a key shares
// the table's path, which names no key, so two equal refusals are answered
// once. Phase one parses nothing under a refused key: no path names its
// entry, so a refusal under it would name a setting the table does not hold.
func entries[V any](p *problems, keys keyRule, table string, m map[string]V) []string {
	var refused FieldErrors
	return slices.DeleteFunc(slices.Sorted(maps.Keys(m)), func(key string) bool {
		err := keys(table, key)
		if err == nil {
			return false
		}
		if r := refusalOf(table, err); !slices.Contains(refused, r) {
			refused = append(refused, r)
			p.errs = append(p.errs, r)
		}
		return true
	})
}
