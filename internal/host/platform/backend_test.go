package platform

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fakeKernel answers each command line it is given in ok with success and
// every other with an error, and records the lines.
type fakeKernel struct {
	ok  map[string]bool
	ran []string
}

func (f *fakeKernel) run(_ context.Context, _ []byte, name string, args ...string) ([]byte, error) {
	line := name + " " + strings.Join(args, " ")
	f.ran = append(f.ran, line)
	if f.ok[line] {
		return nil, nil
	}
	return nil, errors.New("refused: " + line)
}

const (
	nftList  = "nft list tables"
	nftCheck = "nft -c -f -"
	nftRaw   = "iptables -w 30 -t raw -n -L"
	nft6     = "ip6tables -w 30 -t nat -n -L"
)

func TestProbeKernel(t *testing.T) {
	cases := map[string]struct {
		ok   []string
		want Kernel
	}{
		"allOn":     {ok: []string{nftRaw, nft6}, want: Kernel{IPv6NAT: true}},
		"noIPv6NAT": {ok: []string{nftRaw}, want: Kernel{}},
		"noRaw":     {ok: []string{nft6}, want: Kernel{RawOff: true, IPv6NAT: true}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := &fakeKernel{ok: map[string]bool{}}
			for _, l := range tc.ok {
				f.ok[l] = true
			}
			if k := ProbeKernel(t.Context(), f.run); *k != tc.want {
				t.Errorf("kernel = %+v, want %+v (ran %q)", *k, tc.want, f.ran)
			}
		})
	}
}

func TestExec(t *testing.T) {
	t.Run("a failure names its program and exit, never its standard error", func(t *testing.T) {
		_, err := Exec(t.Context(), []byte("canary"), "sh", "-c", "cat >&2; exit 3")
		if err == nil || strings.Contains(err.Error(), "canary") || !strings.Contains(err.Error(), "exit status 3") {
			t.Errorf("err = %v, want the program and its exit, no standard error", err)
		}
	})
	t.Run("stdin in, standard output out", func(t *testing.T) {
		out, err := Exec(t.Context(), []byte("payload"), "sh", "-c", "cat; echo noise >&2")
		if err != nil || string(out) != "payload" {
			t.Errorf("Exec = %q, %v, want the stdin echoed and no stderr", out, err)
		}
	})
}

func TestBridgeNF(t *testing.T) {
	v4, v6 := BridgeNF(tree(t, map[string]string{bridgeNFCall4: "1\n"}))
	if !v4 || v6 {
		t.Errorf("BridgeNF = %t, %t, want true, false", v4, v6)
	}
}

func TestBounded(t *testing.T) {
	old := commandTimeout
	commandTimeout = 20 * time.Millisecond
	t.Cleanup(func() { commandTimeout = old })
	hung := func(ctx context.Context, _ []byte, _ string, _ ...string) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	t.Run("a command past the bound fails naming it", func(t *testing.T) {
		_, err := Bounded(hung)(t.Context(), nil, "nft", "-f", "-")
		if err == nil || !strings.Contains(err.Error(), "nft did not finish within 20ms") {
			t.Errorf("Bounded = %v", err)
		}
	})
	t.Run("a caller's own end is not the bound", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := Bounded(hung)(ctx, nil, "nft", "-f", "-"); !errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "did not finish") {
			t.Errorf("Bounded = %v, want the caller's cancellation", err)
		}
	})
	t.Run("a hung real program is killed at the bound", func(t *testing.T) {
		start := time.Now()
		if _, err := Bounded(Exec)(t.Context(), nil, "sleep", "30"); err == nil || time.Since(start) > 5*time.Second {
			t.Errorf("Exec = %v after %s", err, time.Since(start))
		}
	})
	t.Run("a killed program's children holding its output do not hold the call", func(t *testing.T) {
		start := time.Now()
		if _, err := Bounded(Exec)(t.Context(), nil, "sh", "-c", "sleep 6 & sleep 6"); err == nil || time.Since(start) > 4*time.Second {
			t.Errorf("Exec = %v after %s", err, time.Since(start))
		}
	})
}
