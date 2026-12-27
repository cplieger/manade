package config

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/cplieger/go/envx/v3"
	"github.com/cplieger/go/filesafe"
	"github.com/cplieger/go/masked"
	"github.com/cplieger/go/slogx"
)

// defaultAddressEcho is the endpoint a host learns the machine's public
// addresses from when MANADE_ADDRESS_ECHO is unset; noAddressEcho asks none.
const (
	defaultAddressEcho = "https://cloudflare.com/cdn-cgi/trace"
	noAddressEcho      = "none"
)

// Self is a host's own environment.
type Self struct {
	// Name is the hosts key whose section the host serves: MANADE_HOST, or
	// "default" while it is unset, until the host's naming rule decides.
	Name string
	// JoinToken is MANADE_JOIN_TOKEN or its file's content, opaque here.
	JoinToken masked.Secret
	// JoinTokenFile is MANADE_JOIN_TOKEN_FILE, empty when unset.
	JoinTokenFile string
	// JoinTokenProblem says why the setting gave no token, a file that is
	// gone or a variable left blank. It ends no start: a host that has joined
	// needs none.
	JoinTokenProblem string
	// ControlPlane is MANADE_CONTROL_PLANE, zero when unset.
	ControlPlane ControlPlaneAddr
	// AddressEcho is where the host learns the machine's public IPv4 address
	// and IPv6 /64, empty for nowhere: host-side, since the drop of the
	// machine's own network rests on what it answers.
	AddressEcho string
	// RegistryAuth is the Docker client config the image manager pulls with.
	RegistryAuth RegistryAuth
	// Ceiling bounds every section the host accepts.
	Ceiling  Ceiling
	LogLevel slog.Level
	// NameSet reports MANADE_HOST set.
	NameSet bool
	// LogLevelInvalid reports a LOG_LEVEL that did not parse, so LogLevel is
	// the default; the caller warns once its handler is installed.
	LogLevelInvalid bool
}

// ControlPlaneAddr is where a host dials: Addr, ip:port, or Socket, a
// unix socket's path; one of them when set.
type ControlPlaneAddr struct {
	Addr, Socket string
}

// RegistryAuth is a Docker client config: File, read again at each pull so
// a rotated file takes effect, or the Value itself. Both are empty when the
// host pulls anonymously.
type RegistryAuth struct {
	Value masked.Secret
	File  string
}

// hostCredentials are the control plane's secrets a host refuses to be given.
var hostCredentials = []envx.Key{
	envx.K("GITHUB_APP_PRIVATE_KEY"), envx.K("GITHUB_APP_PRIVATE_KEY_FILE"), envx.K("GITHUB_TOKEN"), envx.K("GITHUB_TOKEN_FILE"),
}

// LoadSelf reads a runner host's environment, joining every failure into
// one error.
func LoadSelf() (*Self, error) {
	s, errs := readSelf()
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	return s, nil
}

func readSelf() (*Self, []error) {
	var errs []error
	s := &Self{Name: cmp.Or(envx.String(envx.K("MANADE_HOST")), defaultHost), NameSet: envx.String(envx.K("MANADE_HOST")) != ""}
	var ok bool
	s.LogLevel, ok = slogx.ParseLevel(envx.String(envx.K("LOG_LEVEL")), slog.LevelInfo)
	s.LogLevelInvalid = !ok
	if err := CheckHostName(s.Name); err != nil {
		errs = append(errs, fmt.Errorf("MANADE_HOST: %w", err))
	}
	var err error
	if s.AddressEcho, err = parseEcho(cmp.Or(envx.String(envx.K("MANADE_ADDRESS_ECHO")), defaultAddressEcho)); err != nil {
		errs = append(errs, fmt.Errorf("MANADE_ADDRESS_ECHO: %w", err))
	}
	if s.RegistryAuth, err = readRegistryAuth(); err != nil {
		errs = append(errs, err)
	}
	if s.ControlPlane, err = parseControlPlane(envx.String(envx.K("MANADE_CONTROL_PLANE"))); err != nil {
		errs = append(errs, fmt.Errorf("MANADE_CONTROL_PLANE: %w", err))
	}
	if err = s.readJoinToken(); err != nil {
		errs = append(errs, err)
	}
	if s.Ceiling, err = readCeiling(); err != nil {
		errs = append(errs, err)
	}
	if s.AddressEcho == "" && len(s.Ceiling.Block) == 0 {
		s.Ceiling.Warnings = append(s.Ceiling.Warnings, "MANADE_ADDRESS_ECHO=none: jobs with internet access can reach this machine's own public address; list it in MANADE_BLOCK")
	}
	for _, key := range hostCredentials {
		if envx.String(key) != "" {
			errs = append(errs, fmt.Errorf("%s: a host is never given the control plane's GitHub credential; remove it from this host's environment", key.String()))
		}
	}
	return s, errs
}

// readJoinToken reads MANADE_JOIN_TOKEN or its _FILE form; no error quotes
// the value.
func (s *Self) readJoinToken() error {
	key := envx.K("MANADE_JOIN_TOKEN")
	file, ok, err := envx.SecretFilePath(key)
	if err != nil {
		s.JoinTokenProblem = err.Error()
		return nil
	}
	if ok && !filepath.IsAbs(file) {
		return fmt.Errorf("MANADE_JOIN_TOKEN_FILE: %w", invalid("want an absolute path"))
	}
	s.JoinTokenFile = file
	if s.JoinToken, _, err = envx.OptionalSecret(key); err != nil {
		s.JoinTokenProblem = err.Error()
	}
	return nil
}

// parseControlPlane reads MANADE_CONTROL_PLANE: an IP literal and port, or
// unix:// and an absolute, clean path. The error quotes nothing of raw.
func parseControlPlane(raw string) (ControlPlaneAddr, error) {
	if raw == "" {
		return ControlPlaneAddr{}, nil
	}
	if path, ok := strings.CutPrefix(raw, "unix://"); ok {
		if _, err := parseHostPath(path); err == nil {
			return ControlPlaneAddr{Socket: path}, nil
		}
	} else if CheckDialAddress(raw) == nil {
		return ControlPlaneAddr{Addr: raw}, nil
	}
	return ControlPlaneAddr{}, problemError("want ip:port or unix://path, not a host name")
}

// readRegistryAuth reads MANADE_REGISTRY_AUTH or MANADE_REGISTRY_AUTH_FILE,
// the file when both are set. The file form keeps its path, not its content:
// the image manager reads it at each pull. The path must be absolute, because
// mount checks compare it as written. No error quotes the value or the path.
func readRegistryAuth() (RegistryAuth, error) {
	key := envx.K("MANADE_REGISTRY_AUTH")
	file, ok, err := envx.SecretFilePath(key)
	if err != nil {
		return RegistryAuth{}, err
	}
	if ok && !filepath.IsAbs(file) {
		return RegistryAuth{}, fmt.Errorf("MANADE_REGISTRY_AUTH_FILE: %w", invalid("want an absolute path"))
	}
	value, _, err := envx.Source{Open: openLinked}.OptionalSecret(key)
	if ok {
		// The read was for envx's warnings about the file. One it cannot read
		// is the next pull's error: the file may still come.
		return RegistryAuth{File: file}, nil
	}
	return RegistryAuth{Value: value}, err
}

// openLinked opens the regular file path leads to through any links, as a
// pull reads it.
func openLinked(path string) (fs.File, error) {
	file, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	f, _, err := filesafe.OpenRegularNoFollow(file)
	if err != nil {
		return nil, err
	}
	return f, nil
}

func parseEcho(raw string) (string, error) {
	if raw == noAddressEcho {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != schemeHTTPS || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return "", invalid("want an https:// URL, or none")
	}
	return raw, nil
}
