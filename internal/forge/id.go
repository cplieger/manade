// Package forge is what manade's forge-neutral code knows of a forge: the
// identity of an account or a repository on it.
package forge

import (
	"errors"
	"strconv"
	"strings"
)

// Kind is a forge's name as an identity writes it.
type Kind string

// GitHub is the one forge this build has an adapter for.
const GitHub Kind = "github"

// ErrUnknown is an identity naming a forge this build has no adapter for:
// the API's forge_unknown.
var ErrUnknown = errors.New("forge_unknown")

// ParseID's refusals name the rule broken, never the text read, which can be
// an operator's or a client's.
var (
	errNotIdentity = errors.New("forge: an identity is <forge>:<id>")
	errNotGitHubID = errors.New("forge: a GitHub ID is a positive decimal number")
)

// Known reports whether this build has an adapter for k.
func Known(k Kind) bool { return k == GitHub }

// ID is an account's or a repository's identity: its forge and the forge's
// own ID for it, written <forge>:<id>, so two forges' IDs never collide.
type ID struct {
	Forge  Kind
	Native string
}

// ParseID reads an identity. One naming another forge fails with
// ErrUnknown; a GitHub ID is a positive decimal int64 with no sign or
// leading zero.
func ParseID(s string) (ID, error) {
	kind, native, ok := strings.Cut(s, ":")
	if !ok || kind == "" {
		return ID{}, errNotIdentity
	}
	if !Known(Kind(kind)) {
		return ID{}, ErrUnknown
	}
	n, err := strconv.ParseInt(native, 10, 64)
	if err != nil || n <= 0 || strconv.FormatInt(n, 10) != native {
		return ID{}, errNotGitHubID
	}
	return ID{Forge: GitHub, Native: native}, nil
}

// IsZero reports whether id names nothing.
func (id ID) IsZero() bool { return id == ID{} }

func (id ID) String() string { return string(id.Forge) + ":" + id.Native }

// MarshalText refuses the zero ID, which names nothing.
func (id ID) MarshalText() ([]byte, error) {
	if id.IsZero() {
		return nil, errors.New("forge: the zero identity names nothing")
	}
	return []byte(id.String()), nil
}

// UnmarshalText reads an identity as ParseID does.
func (id *ID) UnmarshalText(b []byte) error {
	v, err := ParseID(string(b))
	if err != nil {
		return err
	}
	*id = v
	return nil
}

// SchemaDescriptor names the identity's stored form, the text MarshalText
// writes, for the store's JSON codec.
func (ID) SchemaDescriptor() string { return "forge.id.text" }
