package config

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"

	"github.com/cplieger/go/core/envx"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/httpserver/v3"
)

// defaultOpsAddr is OPS_LISTEN_ADDR's default, the port after the product's
// 7463 and the hosts' 7464 that the fleet's port table, IANA and
// Prometheus's default port allocations all leave free.
const defaultOpsAddr = ":7465"

// AdminSocket is ADMIN_SOCKET, "" for the usual place.
func AdminSocket() string { return envx.String(envx.K("ADMIN_SOCKET")) }

// defaultAddr and defaultPlainAddr are LISTEN_ADDR's and PLAIN_LISTEN_ADDR's, of
// manade's block in cplieger/ci's ports.yaml.
const defaultAddr, defaultPlainAddr = ":29260", ":29263"

// defaultHostsAddr is HOSTS_LISTEN_ADDR's while it is unset.
const defaultHostsAddr = ":7464"

// ControlPlane is the control plane's environment.
type ControlPlane struct {
	// Proxy is GITHUB_PROXY, for every call to GitHub: a URL ParseProxy
	// accepts, zero without it. Its userinfo may hold a password.
	Proxy masked.Secret
	// DataDir holds the store; it is absolute.
	DataDir string
	// Addr is the address of the API over HTTPS, and PlainAddr that of the plain
	// port beside it, which leads there. Neither is ever empty.
	Addr, PlainAddr string
	// OpsAddr is the ops listener's address, never empty.
	OpsAddr string
	// HostsAddr is the TLS host listener's address, empty for none.
	HostsAddr string
	// HostsSocket and AdminSocket are the sockets for the hosts on this machine and
	// for `manade admin`, "" for the usual place.
	HostsSocket, AdminSocket string
	// KeyPath is the key file's absolute path, DATA_DIR/keys/key unset.
	KeyPath string
	// AllowedHosts are ALLOWED_HOSTS's entries, blanks kept so a position
	// counts the operator's commas; internal/hostcheck parses them. They are for the
	// ops port: the API's own names are a setting of the sign-in.
	AllowedHosts []string
}

// LoadControlPlane reads the control plane's environment.
func LoadControlPlane() (*ControlPlane, error) {
	cp := &ControlPlane{
		DataDir:   cmp.Or(envx.String(envx.K("DATA_DIR")), "/data"),
		Addr:      httpserver.ListenAddr(envx.String(envx.K("LISTEN_ADDR")), defaultAddr),
		PlainAddr: httpserver.ListenAddr(envx.String(envx.K("PLAIN_LISTEN_ADDR")), defaultPlainAddr),
		OpsAddr:   httpserver.ListenAddr(envx.String(envx.K("OPS_LISTEN_ADDR")), defaultOpsAddr),

		HostsSocket: envx.String(envx.K("HOSTS_SOCKET")),
		AdminSocket: AdminSocket(),
	}
	// The image's /data is 0755, so the key file gets a directory of its
	// own, which sealed's Create makes at 0700.
	cp.KeyPath = cmp.Or(envx.String(envx.K("KEY_PATH")), filepath.Join(cp.DataDir, "keys", "key"))
	var errs []error
	if !filepath.IsAbs(cp.DataDir) {
		errs = append(errs, errors.New("config: DATA_DIR: want an absolute path"))
	}
	if !filepath.IsAbs(cp.KeyPath) {
		errs = append(errs, errors.New("config: KEY_PATH: want an absolute path"))
	}
	if raw := envx.String(envx.K("GITHUB_PROXY")); raw != "" {
		if _, err := ParseProxy(raw); err != nil {
			errs = append(errs, fmt.Errorf("config: GITHUB_PROXY: %w", err))
		}
		cp.Proxy = masked.NewSecret(raw)
	}
	if raw := envx.String(envx.K("ALLOWED_HOSTS")); raw != "" {
		cp.AllowedHosts = httpserver.SplitHostSetting(raw)
	}
	var err error
	if cp.HostsAddr, err = hostsAddr(); err != nil {
		errs = append(errs, err)
	} else if err = httpserver.CheckListenAddrs(
		httpserver.ListenSetting{Name: "LISTEN_ADDR", Addr: cp.Addr},
		httpserver.ListenSetting{Name: "PLAIN_LISTEN_ADDR", Addr: cp.PlainAddr},
		httpserver.ListenSetting{Name: "OPS_LISTEN_ADDR", Addr: cp.OpsAddr},
		httpserver.ListenSetting{Name: "HOSTS_LISTEN_ADDR", Addr: cp.HostsAddr},
	); err != nil {
		errs = append(errs, fmt.Errorf("config: %w", err))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return cp, nil
}

// hostsAddr reads HOSTS_LISTEN_ADDR: unset is defaultHostsAddr and set
// empty is no listener, so it is read with os.LookupEnv, since envx reads
// empty as unset. A value that is no host:port refuses start; a port that
// does not resolve or bind is the bind's refusal.
func hostsAddr() (string, error) {
	raw, set := os.LookupEnv("HOSTS_LISTEN_ADDR")
	if !set {
		return defaultHostsAddr, nil
	}
	addr := httpserver.ListenAddr(raw, "")
	if addr == "" {
		return "", nil
	}
	if _, port, err := net.SplitHostPort(addr); err != nil || port == "" {
		return "", errors.New("config: HOSTS_LISTEN_ADDR: want host:port, an address to listen on")
	}
	return addr, nil
}

// ParseProxy answers GITHUB_PROXY's value as a URL: http or https, a host,
// no path, query or fragment. No error quotes the value.
func ParseProxy(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != schemeHTTPS) || u.Host == "" ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("want an http:// or https:// proxy URL with a host and no path or query")
	}
	return u, nil
}
