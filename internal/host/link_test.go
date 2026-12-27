package host

import (
	"crypto/rand"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostlink"
)

// tokenFor answers a join token string for name dialing address.
func tokenFor(t *testing.T, name, address string) (string, hostlink.Token) {
	t.Helper()
	tok := hostlink.Token{Name: name, Address: address}
	_, _ = rand.Read(tok.Secret[:])
	_, _ = rand.Read(tok.CAKey[:])
	s := tok.String()
	return s, tok
}

// selfWith answers the host environment LoadSelf reads from MANADE_HOST,
// MANADE_JOIN_TOKEN and MANADE_CONTROL_PLANE, each unset when empty.
func selfWith(t *testing.T, hostVar, token, cp string) *config.Self {
	t.Helper()
	for k, v := range map[string]string{"MANADE_HOST": hostVar, "MANADE_JOIN_TOKEN": token, "MANADE_CONTROL_PLANE": cp} {
		t.Setenv(k, v)
		if v == "" {
			_ = os.Unsetenv(k)
		}
	}
	s, err := config.LoadSelf()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The MANADE_HOST naming rule, one case per rule and arm.
func TestTheHostsNamingRule(t *testing.T) {
	nasToken, nas := tokenFor(t, "nas", "192.0.2.1:7464")
	lanToken, _ := tokenFor(t, "lan", "192.0.2.1:7464")
	id, _ := testIdentity(t, "nas", time.Now().AddDate(1, 0, 0))
	spent := *id
	sum := nas.Spent()
	spent.Token = sum[:]
	for name, tc := range map[string]struct {
		self       *config.Self
		id         *identity
		want       string
		socket     string
		join       string
		connect    bool
		problemHas []string
	}{
		"a socket host named default":         {self: selfWith(t, "", "", ""), want: "default", socket: hostlink.SocketPath},
		"a socket host named by MANADE_HOST":  {self: selfWith(t, "lan", "", ""), want: "lan", socket: hostlink.SocketPath},
		"a socket host on its own socket":     {self: selfWith(t, "", "", "unix:///run/manade/b.sock"), want: "default", socket: "/run/manade/b.sock"},
		"a TCP address with no token":         {self: selfWith(t, "", "", "192.168.1.77:7464"), want: "default", problemHas: []string{"MANADE_CONTROL_PLANE", "join token"}},
		"a token that does not parse":         {self: selfWith(t, "", "manade-join-1.x", ""), want: "default", problemHas: []string{"MANADE_JOIN_TOKEN"}},
		"a first join takes the token's name": {self: selfWith(t, "", nasToken, ""), want: "nas", join: "nas"},
		"a first join under its MANADE_HOST":  {self: selfWith(t, "nas", nasToken, ""), want: "nas", join: "nas"},
		"a first join under another name":     {self: selfWith(t, "lan", nasToken, ""), want: "lan", problemHas: []string{"MANADE_HOST", "join token"}},
		"an identity":                         {self: selfWith(t, "", "", ""), id: id, want: "nas", connect: true},
		"an identity under its MANADE_HOST":   {self: selfWith(t, "nas", "", ""), id: id, want: "nas", connect: true},
		"the spent token ignored":             {self: selfWith(t, "", nasToken, ""), id: &spent, want: "nas", connect: true},
		"a re-join":                           {self: selfWith(t, "", nasToken, ""), id: id, want: "nas", connect: true, join: "nas"},
		"another host's token":                {self: selfWith(t, "", lanToken, ""), id: id, want: "nas", connect: true, problemHas: []string{"join token", "enrolled"}},
		"an identity under another name":      {self: selfWith(t, "lan", "", ""), id: id, want: "lan", problemHas: []string{"MANADE_HOST", "enrolled"}},
		"a rename":                            {self: selfWith(t, "lan", lanToken, ""), id: id, want: "lan", join: "lan"},
		"a rename's token for a third name":   {self: selfWith(t, "lan", nasToken, ""), id: id, want: "lan", problemHas: []string{"MANADE_HOST", "a third"}},
		"a token file that is gone":           {self: &config.Self{Name: "default", JoinTokenProblem: "MANADE_JOIN_TOKEN_FILE: gone"}, want: "default", problemHas: []string{"MANADE_JOIN_TOKEN_FILE"}},
		"an identity and no token file":       {self: &config.Self{Name: "default", JoinTokenProblem: "MANADE_JOIN_TOKEN_FILE: gone"}, id: id, want: "nas", connect: true},
		"a rename and no token file":          {self: &config.Self{Name: "lan", NameSet: true, JoinTokenProblem: "MANADE_JOIN_TOKEN_FILE: gone"}, id: id, want: "lan", problemHas: []string{"MANADE_HOST", "enrolled", "MANADE_JOIN_TOKEN_FILE: gone"}},
		"an identity given a socket":          {self: selfWith(t, "", "", "unix:///run/manade/hosts.sock"), id: id, want: "nas", problemHas: []string{"MANADE_CONTROL_PLANE", "socket"}},
	} {
		t.Run(strings.ReplaceAll(name, "'", ""), func(t *testing.T) {
			got := decide(tc.self, tc.id)
			if got.name != tc.want {
				t.Errorf("name = %q, want %q", got.name, tc.want)
			}
			if got.socket != tc.socket {
				t.Errorf("socket = %q, want %q", got.socket, tc.socket)
			}
			if got.connect != tc.connect {
				t.Errorf("connect = %v, want %v", got.connect, tc.connect)
			}
			switch {
			case tc.join == "" && got.join != nil:
				t.Errorf("enrols with a token for %s, want no enrolment", got.join.Name)
			case tc.join != "" && (got.join == nil || got.join.Name != tc.join):
				t.Errorf("join = %+v, want a token for %s", got.join, tc.join)
			}
			if len(tc.problemHas) == 0 && got.problem != "" {
				t.Errorf("problem = %q, want none", got.problem)
			}
			for _, w := range tc.problemHas {
				if !strings.Contains(got.problem, w) {
					t.Errorf("problem = %q, want it to name %s", got.problem, w)
				}
			}
			if strings.Contains(got.problem, `"lan"`) || strings.Contains(got.problem, `"nas"`) {
				t.Errorf("problem = %q, want no host name in it", got.problem)
			}
		})
	}
}

// linkOf answers a link over identity id saved at a new path, with self.
func linkOf(t *testing.T, self *config.Self, id *identity) *link {
	t.Helper()
	path := t.TempDir() + "/identity/identity.json"
	if id != nil {
		if err := writeIdentity(t.Context(), path, id); err != nil {
			t.Fatal(err)
		}
	}
	l, err := newLink(t.Context(), self, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func addrs(ts []hostlink.Target) []string {
	out := make([]string, len(ts))
	for i, tg := range ts {
		out[i] = tg.Addr
	}
	return out
}

func TestAnEnrolledHostsDialOrder(t *testing.T) {
	id, _ := testIdentity(t, "nas", time.Now().AddDate(1, 0, 0))
	id.Newest, id.LastGood = "10.0.0.1:7464", "10.0.0.2:7464"
	t.Run("newestThenLastGood", func(t *testing.T) {
		l := linkOf(t, selfWith(t, "", "", ""), id)
		if got := addrs(l.targets()); len(got) != 2 || got[0] != "10.0.0.1:7464" || got[1] != "10.0.0.2:7464" {
			t.Errorf("targets = %q, want the newest, then the last good", got)
		}
	})
	t.Run("oneWhenBothAreTheSame", func(t *testing.T) {
		same := *id
		same.LastGood = same.Newest
		l := linkOf(t, selfWith(t, "", "", ""), &same)
		if got := addrs(l.targets()); len(got) != 1 || got[0] != "10.0.0.1:7464" {
			t.Errorf("targets = %q, want the one address", got)
		}
	})
	t.Run("theOverrideAlone", func(t *testing.T) {
		l := linkOf(t, selfWith(t, "", "", "10.0.0.5:7464"), id)
		if got := addrs(l.targets()); len(got) != 1 || got[0] != "10.0.0.5:7464" {
			t.Errorf("targets = %q, want MANADE_CONTROL_PLANE alone", got)
		}
	})
	t.Run("aSavedNameIsNeverDialled", func(t *testing.T) {
		named := *id
		named.Newest = "cp.example:7464"
		l := linkOf(t, selfWith(t, "", "", ""), &named)
		if got := addrs(l.targets()); len(got) != 1 || got[0] != "10.0.0.2:7464" {
			t.Errorf("targets = %q, want the literal last good address alone", got)
		}
	})
	t.Run("noneWhileItDoesNotConnect", func(t *testing.T) {
		l := linkOf(t, selfWith(t, "lan", "", ""), id)
		if got := l.targets(); len(got) != 0 {
			t.Errorf("targets = %q, want none under another MANADE_HOST", addrs(got))
		}
	})
	t.Run("theSocket", func(t *testing.T) {
		l := linkOf(t, selfWith(t, "", "", ""), nil)
		if got := addrs(l.targets()); len(got) != 1 || got[0] != hostlink.SocketPath {
			t.Errorf("targets = %q, want the hosts socket", got)
		}
	})
}

// Every upgrade answered writes the address it went over as the last good
// one, and a section's pool.host_address is saved as the newest.
func TestTheHostsTwoAddresses(t *testing.T) {
	id, _ := testIdentity(t, "nas", time.Now().AddDate(1, 0, 0))
	id.Newest, id.LastGood = "10.0.0.1:7464", "10.0.0.2:7464"
	read := func(t *testing.T, l *link) identity {
		t.Helper()
		got, found, err := readIdentity(t.Context(), l.path)
		if !found || err != nil {
			t.Fatalf("identity: %v, %v", found, err)
		}
		return got
	}
	t.Run("anUpgradeOverTheLastGoodChangesNothing", func(t *testing.T) {
		l := linkOf(t, selfWith(t, "", "", ""), id)
		l.upgraded(hostlink.Target{Addr: "10.0.0.2:7464"})
		if got := read(t, l); got.Newest != "10.0.0.1:7464" || got.LastGood != "10.0.0.2:7464" {
			t.Errorf("addresses = %s, %s", got.Newest, got.LastGood)
		}
	})
	t.Run("anUpgradeOverTheNewestPromotesIt", func(t *testing.T) {
		l := linkOf(t, selfWith(t, "", "", ""), id)
		l.upgraded(hostlink.Target{Addr: "10.0.0.1:7464"})
		if got := read(t, l); got.LastGood != "10.0.0.1:7464" {
			t.Errorf("last good = %s, want the newest", got.LastGood)
		}
		if got := addrs(l.targets()); len(got) != 1 {
			t.Errorf("targets = %q, want the one address", got)
		}
	})
	t.Run("anUpgradeOverTheOverrideRecordsIt", func(t *testing.T) {
		l := linkOf(t, selfWith(t, "", "", "10.0.0.5:7464"), id)
		l.upgraded(hostlink.Target{Addr: "10.0.0.5:7464"})
		if got := read(t, l); got.LastGood != "10.0.0.5:7464" || got.Newest != "10.0.0.1:7464" {
			t.Errorf("addresses = %s, %s; want the override as the last good one", got.Newest, got.LastGood)
		}
	})
	t.Run("aSectionsAddressIsTheNewest", func(t *testing.T) {
		l := linkOf(t, selfWith(t, "", "", ""), id)
		l.sectionAddress(t.Context(), "10.0.0.8:7464")
		if got := read(t, l); got.Newest != "10.0.0.8:7464" || got.LastGood != "10.0.0.2:7464" {
			t.Errorf("addresses = %s, %s", got.Newest, got.LastGood)
		}
		if got := addrs(l.targets()); got[0] != "10.0.0.8:7464" {
			t.Errorf("targets = %q, want the section's address first", got)
		}
		l.sectionAddress(t.Context(), "")
		if got := read(t, l); got.Newest != "10.0.0.8:7464" {
			t.Errorf("a section with no address replaced the newest with %q", got.Newest)
		}
	})
	t.Run("aSocketHostWritesNothing", func(t *testing.T) {
		l := linkOf(t, selfWith(t, "", "", ""), nil)
		l.upgraded(hostlink.Target{Addr: hostlink.SocketPath})
		l.sectionAddress(t.Context(), "192.0.2.1:7464")
		if _, found, _ := readIdentity(t.Context(), l.path); found {
			t.Error("a socket host wrote an identity")
		}
	})
}

// The renewal timer is armed from the identity file's certificate, 120 days
// before its NotAfter.
func TestTheRenewalTimerArmsFromTheIdentityFile(t *testing.T) {
	now := time.Now()
	for name, tc := range map[string]struct {
		left time.Duration
		due  bool
	}{
		"200 days left": {200 * 24 * time.Hour, false},
		"100 days left": {100 * 24 * time.Hour, true},
	} {
		t.Run(strings.ReplaceAll(name, " ", ""), func(t *testing.T) {
			id, _ := testIdentity(t, "nas", now.Add(tc.left))
			l := linkOf(t, selfWith(t, "", "", ""), id)
			l.now = func() time.Time { return now }
			if got := l.renewDue(); got != tc.due {
				t.Errorf("renewal due = %v, want %v", got, tc.due)
			}
			if want := now.Add(tc.left - renewBefore); !l.renewAt.Equal(want.Truncate(time.Second)) && !l.renewAt.Equal(want) {
				t.Errorf("armed at %v, want %v", l.renewAt, want)
			}
		})
	}
}

// What the host logs at its start fits what it then does: an error when it
// dials nothing, one hint when it has joined and only its token file is gone.
func TestTheHostSaysWhatATokenFileThatIsGoneMeans(t *testing.T) {
	id, _ := testIdentity(t, "nas", time.Now().AddDate(1, 0, 0))
	gone := &config.Self{Name: "default", JoinTokenProblem: "MANADE_JOIN_TOKEN_FILE: gone"}
	renamed := *gone
	renamed.Name, renamed.NameSet = "lan", true
	for name, tc := range map[string]struct {
		self *config.Self
		id   *identity
		want string
	}{
		"not joined": {gone, nil, "level=ERROR"},
		"joined":     {gone, id, "level=WARN msg=\"The join token could not be read"},
		"renamed":    {&renamed, id, "level=ERROR"},
	} {
		t.Run(name, func(t *testing.T) {
			path := t.TempDir() + "/identity/identity.json"
			if tc.id != nil {
				if err := writeIdentity(t.Context(), path, tc.id); err != nil {
					t.Fatal(err)
				}
			}
			var logs strings.Builder
			if _, err := newLink(t.Context(), tc.self, path, slog.New(slog.NewTextHandler(&logs, nil))); err != nil {
				t.Fatal(err)
			}
			if got := logs.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, tc.want) || !strings.Contains(got, "MANADE_JOIN_TOKEN_FILE: gone") {
				t.Errorf("logged %q, want one line with %q and the file's problem", got, tc.want)
			}
		})
	}
}
