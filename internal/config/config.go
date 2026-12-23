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
	"reflect"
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
// environment's settings. prev is the model data replaces, or nil for a
// first document; the rules on a profile being deleted and on a retiring
// default profile read it.
func build(cfg *Config, data []byte, prev *Config, facts Facts) error {
	var d document
	if err := decode(data, &d); err != nil {
		return err
	}
	var p problems
	cfg.ceilings = facts.Ceilings
	d.apply(cfg, &p)
	cfg.checkAccess(&p)
	cfg.checkServed(prev, facts.Inventory, &p)
	if prev != nil {
		cfg.checkDeleting(prev, &p)
	}
	return p.err()
}

// decode decodes data into v under the shared JSON input rule, answering a
// refusal as FieldErrors holding its one field.
func decode(data []byte, v any) error {
	lim := jsonx.DefaultLimits()
	lim.RefuseUnknownFields = true
	if err := jsonx.Unmarshal(data, v, lim); err != nil {
		return FieldErrors{decodeError(reflect.TypeOf(v), data, err)}
	}
	return nil
}

// decodeError answers a document of type schema that did not decode as its
// one refusal, the first the decoder reports. The decoder's own text quotes
// the input, so only its class is kept.
func decodeError(schema reflect.Type, data []byte, err error) FieldError {
	if le, ok := errors.AsType[*jsonx.LimitError](err); ok {
		return limitRefusal(le)
	}
	if oe, ok := errors.AsType[*jsonx.OffsetError](err); ok {
		return offsetRefusal(schema, data, oe)
	}
	if te, ok := errors.AsType[*jsonv1.UnmarshalTypeError](err); ok && te.Type != nil {
		return typeRefusal(schema, data, te)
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
func offsetRefusal(schema reflect.Type, data []byte, oe *jsonx.OffsetError) FieldError {
	ptr, in, inObject := pointerAt(data, oe.Offset)
	holder := ptr
	if inObject {
		holder = ptr.Parent()
	}
	at := func(p jsontext.Pointer, code errcode.Code, msg string) FieldError {
		return FieldError{Path: cmp.Or(pointerPath(schema, p, in), documentPath), Code: code, Message: msg}
	}
	switch {
	case errors.Is(oe, jsonx.ErrUnknownField) && pointerPath(schema, holder, in) == "":
		return at(holder, errcode.FieldUnknown, "the document holds an unknown key")
	case errors.Is(oe, jsonx.ErrUnknownField):
		return at(holder, errcode.FieldUnknown, "holds an unknown key")
	case errors.Is(oe, jsonx.ErrDuplicateKey):
		return at(holder, errcode.FieldDuplicate, "repeats a key")
	case errors.Is(oe, jsonx.ErrInvalidUTF8):
		return at(ptr, errcode.FieldMalformed, "want valid UTF-8 text")
	case errors.Is(oe, jsonx.ErrTrailingData):
		return at("", errcode.FieldMalformed, "want one JSON object")
	}
	return at(ptr, errcode.FieldMalformed, "want one JSON object: the document is not valid JSON")
}

// typeRefusal answers a value of another kind than its field's.
// encoding/json counts te.Offset from the value it decodes, which starts
// after the whitespace before the document.
func typeRefusal(schema reflect.Type, data []byte, te *jsonv1.UnmarshalTypeError) FieldError {
	lead := len(data) - len(bytes.TrimLeft(data, " \t\r\n"))
	ptr, in, _ := pointerAt(data, lead+int(te.Offset))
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
	return FieldError{Path: cmp.Or(pointerPath(schema, ptr, in), documentPath), Code: errcode.FieldMalformed, Message: msg}
}

// pointerAt answers the pointer to what data holds at byte off, the kind of
// each container its tokens are read in, '{' or '[' by depth, and whether
// its last token is a member name of an object, so the object holding that
// member is its parent.
func pointerAt(data []byte, off int) (jsontext.Pointer, []jsontext.Kind, bool) {
	dec := jsontext.NewDecoder(bytes.NewReader(data), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	for dec.InputOffset() < int64(off) {
		if _, err := dec.ReadToken(); err != nil {
			break
		}
	}
	in := make([]jsontext.Kind, dec.StackDepth())
	for i := range in {
		in[i], _ = dec.StackIndex(i + 1)
	}
	kind, n := dec.StackIndex(dec.StackDepth())
	return dec.StackPointer(), in, kind == '{' && n > 0
}

// pointerPath answers a JSON pointer into a document of type schema, whose
// tokens are read in containers of the kinds in, as a field path from the
// schema's own member names and list indices. It ends at the first token the
// schema does not model there, in a container of that kind, so a key the
// operator chose under a value of another shape never reaches it. A table's
// key goes through its entry path, which ends the path at the table for a key
// that is not a name.
func pointerPath(schema reflect.Type, ptr jsontext.Pointer, in []jsontext.Kind) string {
	var b strings.Builder
	t, member := schema, ""
	for tok := range ptr.Tokens() {
		var ok bool
		if t, member, ok = pathStep(t, member, tok, in[0], &b); !ok {
			break
		}
		in = in[1:]
	}
	return b.String()
}

// pathStep writes token tok of a pointer, read in a container of kind in that
// is a value of type t, the member named member or no member, onto b. It
// answers the type and the member name tok reaches, or false where t does not
// model tok: a list's index is read in a list and a table's key in an object,
// and no member is named as an index.
func pathStep(t reflect.Type, member, tok string, in jsontext.Kind, b *strings.Builder) (reflect.Type, string, bool) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	entry, isTable := entryPaths[member]
	switch {
	case t.Kind() == reflect.Map && isTable && in == '{':
		at := entry(tok)
		if at == member {
			return nil, "", false
		}
		b.WriteString(strings.TrimPrefix(at, member))
		return t.Elem(), "", true
	case t.Kind() == reflect.Slice && t != rawValue && in == '[':
		b.WriteString("[" + tok + "]")
		return t.Elem(), "", true
	case t.Kind() == reflect.Struct:
		name, f, ok := jsonMember(t, tok)
		if !ok {
			return nil, "", false
		}
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(name)
		return f.Type, name, true
	}
	return nil, "", false
}

// rawValue is a member the document keeps as raw JSON: its path ends there.
var rawValue = reflect.TypeFor[jsontext.Value]()

// jsonMember answers the declared name and the field of struct t that JSON
// member name decodes into: the member of that exact name, else one equal to
// it under case folding, as encoding/json matches them.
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

// entryPaths gives each of the document's maps the field path of its entry
// by key; a path that is the table alone ends the pointer's path there.
var entryPaths = map[string]func(string) string{
	hostsTable: HostPath, profilesTable: profilePath, repositoriesTable: repositoryPath,
}
