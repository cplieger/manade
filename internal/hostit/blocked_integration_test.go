//go:build integration

package hostit

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/hostapi"
)

// What a job may not reach fails at once: a private address on any host that
// is not open, and without the internet every other address and name. Each
// script ends 0 only when the attempt was refused before its patience ended.
func TestABlockedConnectionEndsAtOnce(t *testing.T) {
	to := func(addr string) string {
		return "out=$(timeout 5 bash -c '</dev/tcp/" + addr + "/443' 2>&1); echo \"$out\"; [[ $out == *'No route to host'* ]]"
	}
	profile := func(name, script string) string {
		return strconv.Quote(name) + `: {"image": "base", "milli_cpus": 1000, "memory_bytes": 536870912, "pids": 1024, "max_lifetime_ms": 7200000, "idle_timeout_ms": 600000, "command": ["/bin/bash", "-c", ` + strconv.Quote(script) + `]}`
	}
	for _, tc := range []struct {
		name, host string
		profiles   map[string]string
	}{
		{"internet", `{"egress": {"internet": true}}`, map[string]string{"private": to("10.255.255.1")}},
		{"closed", `{}`, map[string]string{
			"private": to("10.255.255.1"),
			"public":  to("9.9.9.9"),
			"name":    "timeout 5 getent ahosts registry.npmjs.org; [ $? -eq 2 ]",
			"github":  "timeout 20 bash -c '</dev/tcp/github.com/443'",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := startHost(t, newControlPlane(t), nil)
			if _, err := h.deliver(1, settings(tc.host)); err != nil {
				t.Fatal(err)
			}
			h.up(hashOf(t, settings(tc.host)))
			h.load("base")
			var ps []string
			for name, script := range tc.profiles {
				ps = append(ps, profile(name, script))
			}
			if _, err := h.deliver(2, settings(tc.host, ps...)); err != nil {
				t.Fatal(err)
			}
			h.await("every profile ready", 5*time.Minute, func(st *hostapi.Status) bool {
				return len(st.Profiles) == len(ps) && !slices.ContainsFunc(st.Profiles, func(p hostapi.ProfileStatus) bool { return !p.Ready })
			})
			for name := range tc.profiles {
				t.Run(name, func(t *testing.T) {
					r, logs := h.run(t, name, 2*time.Minute)
					if *r.ExitCode != 0 {
						t.Errorf("exit %d, logs:\n%s", *r.ExitCode, logs)
					}
					if refused := slices.Contains(r.BlockedNames, "registry.npmjs.org"); refused != (name == "name") {
						t.Errorf("beside the job: %q", r.BlockedNames)
					}
				})
			}
			rep, err := h.api().Probe(t.Context(), 10*time.Minute)
			if err != nil || !rep.Proven {
				t.Errorf("the host's own proof: %v, %+v", err, rep)
			}
		})
	}
}
