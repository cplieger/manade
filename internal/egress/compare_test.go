package egress

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testdata/readback holds what Linux 6.12's `nft -j list ruleset` listed in
// docker:29-dind after each golden was loaded twice, its reject statements
// written in later; TestCompareAcceptsALiveListing asks the kernel again.

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "readback", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func readBack(t *testing.T, sc string) []byte {
	t.Helper()
	return readFixture(t, sc+".nft.json")
}

func generate(t *testing.T, name string) *Ruleset {
	t.Helper()
	for _, sc := range scenarios() {
		if sc.name == name {
			rs, err := Generate(&sc.in)
			if err != nil {
				t.Fatal(err)
			}
			return rs
		}
	}
	t.Fatalf("no scenario %s", name)
	return nil
}

// edit replaces old with new in b exactly once, so a fixture edit that
// stops matching fails the test instead of passing it vacuously.
func edit(t *testing.T, b []byte, old, new string) []byte {
	t.Helper()
	if n := strings.Count(string(b), old); n != 1 {
		t.Fatalf("%q occurs %d times in the fixture, want 1", old, n)
	}
	return []byte(strings.Replace(string(b), old, new, 1))
}

func TestCompareAcceptsTheKernelsListing(t *testing.T) {
	t.Parallel()
	for _, sc := range scenarios() {
		t.Run(sc.name, func(t *testing.T) {
			t.Parallel()
			if err := generate(t, sc.name).Compare(readBack(t, sc.name)); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestCompareNFT(t *testing.T) {
	t.Parallel()
	v6 := readFixture(t, "ipv6.nft.json")
	off := readFixture(t, "ipv6-internet-off.nft.json")
	forwardChain := `"name": "forward", "handle": 1, "type": "filter", "hook": "forward", "prio": -10, "policy": "accept"`
	for _, tc := range []struct {
		name, sc string
		data     []byte
		want     string
	}{
		{
			"priorityZero", "ipv6", edit(t, v6, forwardChain, strings.Replace(forwardChain, `"prio": -10`, `"prio": 0`, 1)),
			"chain forward is type filter hook forward priority 0 policy accept, want type filter hook forward priority -10",
		},
		{
			"otherHook", "ipv6", edit(t, v6, forwardChain, strings.Replace(forwardChain, `"hook": "forward"`, `"hook": "prerouting"`, 1)),
			"chain forward is type filter hook prerouting",
		},
		{
			"policyDrop", "ipv6", edit(t, v6, forwardChain, strings.Replace(forwardChain, `"policy": "accept"`, `"policy": "drop"`, 1)),
			"policy drop",
		},
		{"natTableMissing", "ipv6", stripNAT(t, v6, true), "table ip6 manade-nat is missing"},
		{"natRuleMissing", "ipv6", stripNAT(t, v6, false), "table ip6 manade-nat chain postrouting: rule 1 is missing"},
		{
			"ruleChanged", "ipv6", edit(t, v6, `{"match": {"op": "==", "left": {"payload": {"protocol": "ip", "field": "daddr"}}, "right": "1.1.1.1"}}`,
				`{"match": {"op": "==", "left": {"payload": {"protocol": "ip", "field": "daddr"}}, "right": "1.0.0.1"}}`),
			"table inet manade chain output: rule 6 is",
		},
		{
			"setTypeChanged", "ipv6-internet-off", edit(t, off, `"name": "manade-gh4", "table": "manade", "type": "ipv4_addr", "handle": 8, "size": 65536`,
				`"name": "manade-gh4", "table": "manade", "type": "ipv4_addr", "handle": 8, "size": 1024`),
			"set manade-gh4 is ipv4_addr flags [timeout] size 1024, want ipv4_addr flags [timeout] size 65536",
		},
		{"closedHostOpened", "ipv6", readFixture(t, "open.nft.json"), "table inet manade is missing"},
		{"openHostClosed", "open", v6, "table inet manade is loaded where none belongs"},
		{"notJSON", "ipv6", []byte("table inet manade {"), "reading nft's JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := generate(t, tc.sc).Compare(tc.data)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Compare = %v, want an error containing %q", err, tc.want)
			}
		})
	}
	t.Run("setElementsAndCountersChanged", func(t *testing.T) {
		t.Parallel()
		data := edit(t, off, `{"elem": {"val": "140.82.112.3", "timeout": 3600, "expires": 3599}}, `, "")
		data = edit(t, data, `"val": "140.82.112.4", "timeout": 1801, "expires": 1800`, `"val": "140.82.112.9", "timeout": 600, "expires": 7`)
		data = []byte(strings.ReplaceAll(string(data), `"counter": {"packets": 0, "bytes": 0}`, `"counter": {"packets": 12, "bytes": 720}`))
		if err := generate(t, "ipv6-internet-off").Compare(data); err != nil {
			t.Error(err)
		}
	})
	t.Run("closedThenOpen", func(t *testing.T) {
		t.Parallel()
		if err := generate(t, "open").Compare(readFixture(t, "ipv6-then-open.nft.json")); err != nil {
			t.Error(err)
		}
	})
}

// stripNAT drops the masquerade rule from an nft listing, and with table
// its table and chain too.
func stripNAT(t *testing.T, data []byte, table bool) []byte {
	t.Helper()
	var doc struct {
		Nftables []map[string]json.RawMessage `json:"nftables"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	kept := doc.Nftables[:0]
	dropped := 0
	for _, obj := range doc.Nftables {
		var hdr struct{ Family, Table, Name string }
		kind := ""
		for k, raw := range obj {
			kind = k
			_ = json.Unmarshal(raw, &hdr)
		}
		natTable := hdr.Family == "ip6" && (hdr.Table == nftNATTable || (kind == "table" && hdr.Name == nftNATTable))
		if natTable && (kind == "rule" || table) {
			dropped++
			continue
		}
		kept = append(kept, obj)
	}
	if want := map[bool]int{false: 1, true: 3}[table]; dropped != want {
		t.Fatalf("dropped %d objects from the fixture, want %d", dropped, want)
	}
	doc.Nftables = kept
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
