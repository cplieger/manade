package netsetup

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func TestResolvConfWrittenInPlace(t *testing.T) {
	r := tree(t, map[string]string{resolvConf: "# ExtServers: [host(192.168.1.1)]\nnameserver 127.0.0.11\noptions ndots:0\n"})
	before, err := os.Stat(r.Path(resolvConf))
	if err != nil {
		t.Fatal(err)
	}
	orig, err := ReadOriginal(r)
	if err != nil || !slices.Equal(orig.Addrs, []netip.Addr{addr("192.168.1.1")}) {
		t.Fatalf("ReadOriginal = %+v, %v, want the ExtServers upstream", orig, err)
	}
	content := ResolvConf()
	if string(content) != "nameserver 127.0.0.1\n" {
		t.Errorf("ResolvConf = %q, want the host's own forwarder alone", content)
	}
	if err := WriteResolvConf(r, content); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(r.Path(resolvConf))
	if err != nil {
		t.Fatal(err)
	}
	if before.Sys().(*syscall.Stat_t).Ino != after.Sys().(*syscall.Stat_t).Ino {
		t.Error("the file was replaced, not rewritten: a bind-mounted resolv.conf refuses a rename")
	}
	if holds, err := ResolvConfHolds(r, content); !holds || err != nil {
		t.Errorf("ResolvConfHolds = %t, %v after the write", holds, err)
	}
	if holds, _ := ResolvConfHolds(r, []byte("nameserver 9.9.9.9\n")); holds {
		t.Error("ResolvConfHolds matched other content")
	}
}

// From the write of resolv.conf on, a lookup asks the host's forwarder,
// whatever resolver Go still remembers.
func TestAfterTheWriteALookupAsksTheForwarder(t *testing.T) {
	rewritten.Store(false)
	asked := func() string {
		c, err := Resolver().Dial(t.Context(), "udp", "127.0.0.9:53")
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		return c.RemoteAddr().String()
	}
	if got := asked(); got != "127.0.0.9:53" {
		t.Errorf("before the write a lookup asks %s, want the container's resolver", got)
	}
	if err := WriteResolvConf(tree(t, map[string]string{resolvConf: "nameserver 127.0.0.9\n"}), ResolvConf()); err != nil {
		t.Fatal(err)
	}
	if got := asked(); got != "127.0.0.1:53" {
		t.Errorf("after the write a lookup asks %s, want the host's forwarder", got)
	}
}

func TestCheckName(t *testing.T) {
	t.Run("asks the host's forwarder", func(t *testing.T) {
		var asked []string
		lookup := func(_ context.Context, s netip.Addr, name string) ([]netip.Addr, error) {
			asked = append(asked, s.String()+" "+name)
			return []netip.Addr{addr("140.82.112.6")}, nil
		}
		if err := CheckName(t.Context(), section(), lookup); err != nil {
			t.Errorf("CheckName = %v", err)
		}
		if !slices.Equal(asked, []string{"127.0.0.1 api.github.com"}) {
			t.Errorf("asked %q", asked)
		}
	})
	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"a failed lookup": {err: &net.DNSError{Err: "i/o timeout", Name: "api.github.com", Server: "192.0.2.53:53", IsTimeout: true}, want: "the name did not resolve"},
		"no address":      {want: "no address"},
	} {
		t.Run(name, func(t *testing.T) {
			lookup := func(context.Context, netip.Addr, string) ([]netip.Addr, error) { return nil, tc.err }
			err := CheckName(t.Context(), section(), lookup)
			for _, want := range []string{"hosts[lan].dns", tc.want} {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("CheckName = %v, want it to name %q", err, want)
				}
			}
			if err != nil && namesAServer(err) {
				t.Errorf("CheckName = %v, want no resolver's address", err)
			}
		})
	}
}

func namesAServer(err error) bool {
	return slices.ContainsFunc([]string{"1.1.1.1", "8.8.8.8", "192.0.2.53"}, func(a string) bool { return strings.Contains(err.Error(), a) })
}

func TestCheckIPv6(t *testing.T) {
	global := []netip.Addr{addr("fd00:c8::2"), addr("2a01:e0a:1259:2710::b")}
	t.Run("every prerequisite", func(t *testing.T) {
		own, err := CheckIPv6(global, Routes{Gateway6: addr("fd00:c8::1")}, true)
		if err != nil || own != pfx("2a01:e0a:1259:2710::/64") {
			t.Errorf("CheckIPv6 = %v, %v, want the global address's /64", own, err)
		}
	})
	t.Run("a ULA address alone gives no own /64", func(t *testing.T) {
		own, err := CheckIPv6(global[:1], Routes{Gateway6: addr("fd00:c8::1")}, true)
		if err != nil || own.IsValid() {
			t.Errorf("CheckIPv6 = %v, %v, want no own /64", own, err)
		}
	})
	t.Run("the floor kernel names all three", func(t *testing.T) {
		_, err := CheckIPv6(nil, Routes{}, false)
		for _, want := range []string{"no IPv6 address", "no IPv6 default route", "no IPv6 nat table"} {
			if !errors.Is(err, errNoIPv6) || !strings.Contains(err.Error(), want) {
				t.Errorf("CheckIPv6 = %v, want ErrNoIPv6 naming %q", err, want)
			}
		}
	})
}

func TestCheckUpstreams(t *testing.T) {
	answering := func(ok ...string) Lookup {
		return func(_ context.Context, s netip.Addr, name string) ([]netip.Addr, error) {
			if name != "api.github.com" {
				return nil, errors.New("asked for " + name)
			}
			if slices.Contains(ok, s.String()) {
				return []netip.Addr{addr("140.82.112.6")}, nil
			}
			if s.String() == "8.8.8.8" {
				return nil, nil
			}
			return nil, &net.DNSError{Err: "i/o timeout", Name: "api.github.com", Server: "192.0.2.53:53", IsTimeout: true}
		}
	}
	t.Run("one resolver answering is enough", func(t *testing.T) {
		if err := CheckUpstreams(t.Context(), section(), answering("8.8.8.8")); err != nil {
			t.Errorf("CheckUpstreams = %v", err)
		}
	})
	t.Run("none answering names each", func(t *testing.T) {
		err := CheckUpstreams(t.Context(), section(), answering())
		for _, want := range []string{"api.github.com", "hosts[lan].dns[0]: the name did not resolve", "hosts[lan].dns[1]: no address"} {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("CheckUpstreams = %v, want it to name %q", err, want)
			}
		}
		if err != nil && namesAServer(err) {
			t.Errorf("CheckUpstreams = %v, want no resolver's address", err)
		}
	})
}

// A real lookup's failure names no resolver's address.
func TestCheckNameNamesNoResolver(t *testing.T) {
	lookup := func(context.Context, netip.Addr, string) ([]netip.Addr, error) {
		return nil, &net.DNSError{Err: "no such host", Name: "api.github.com", Server: "1.1.1.1:53", IsNotFound: true}
	}
	err := CheckName(t.Context(), section(), lookup)
	if err == nil || strings.Contains(err.Error(), "1.1.1.1") || !strings.Contains(err.Error(), "did not resolve") {
		t.Errorf("CheckName = %v, want the lookup's class and no resolver", err)
	}
	if err := CheckUpstreams(t.Context(), section(), lookup); err == nil || strings.Contains(err.Error(), "1.1.1.1") {
		t.Errorf("CheckUpstreams = %v, want no resolver", err)
	}
}
