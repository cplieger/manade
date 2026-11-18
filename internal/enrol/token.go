package enrol

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"

	"github.com/cplieger/manade/internal/config"
)

// tokenPrefix names the join token's format.
const tokenPrefix = "manade-join-1." //nolint:gosec // G101: a format prefix, not a credential

// Token is a join token: the host's name, the address it dials first, the
// SHA-256 of the pool CA's public key it checks the control plane by, and
// the random secret it spends at /enrol.
type Token struct {
	Name    string
	Address string
	CAKey   [32]byte
	Secret  [32]byte
}

// tokenWire is the token's payload.
type tokenWire struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	CA      []byte `json:"ca"`
	Secret  []byte `json:"secret"`
}

// String answers the token as the one string a host is given.
func (t *Token) String() string {
	//nolint:gosec // G117: the token string exists to carry its secret to the host
	b, err := json.Marshal(tokenWire{Name: t.Name, Address: t.Address, CA: t.CAKey[:], Secret: t.Secret[:]})
	if err != nil {
		panic(err) // a struct of strings and bytes always marshals
	}
	return tokenPrefix + base64.RawURLEncoding.EncodeToString(b)
}

// errToken is every refusal of a token string; it never quotes the input.
var errToken = errors.New("enrol: not a manade join token")

// ParseToken parses a token String made, around any surrounding space.
func ParseToken(s string) (Token, error) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(s), tokenPrefix)
	if !ok {
		return Token{}, fmt.Errorf("%w: it does not start with %s", errToken, tokenPrefix)
	}
	raw, err := base64.RawURLEncoding.DecodeString(rest)
	if err != nil {
		return Token{}, fmt.Errorf("%w: its payload is not base64url", errToken)
	}
	var w tokenWire
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&w) != nil || dec.Decode(&struct{}{}) != io.EOF {
		return Token{}, fmt.Errorf("%w: its payload does not decode", errToken)
	}
	if config.CheckHostName(w.Name) != nil {
		return Token{}, fmt.Errorf("%w: its host name is not a DNS label", errToken)
	}
	if checkAddress(w.Address) != nil {
		return Token{}, fmt.Errorf("%w: its address is not host:port", errToken)
	}
	if len(w.CA) != 32 || len(w.Secret) != 32 {
		return Token{}, fmt.Errorf("%w: its key hash or secret is not 32 bytes", errToken)
	}
	return Token{Name: w.Name, Address: w.Address, CAKey: [32]byte(w.CA), Secret: [32]byte(w.Secret)}, nil
}

// checkAddress refuses an address that is not host:port with a port from 1
// to 65535.
func checkAddress(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return errors.New("want host:port")
	}
	if host == "" {
		return errors.New("want host:port with a host")
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
		return errors.New("want a port from 1 to 65535")
	}
	return nil
}
