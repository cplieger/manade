package main

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/settings/settingstest"
	"github.com/cplieger/manade/internal/store"
)

// openStoreAt opens the store under dataDir, as the control plane does.
func openStoreAt(dataDir string) (*store.Store, error) {
	return store.Open(context.Background(), dataDir, store.Options{})
}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := openStoreAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	settingstest.Confirm(t, st.DB())
	return st
}

// What the pool records of its scale sets reads back as it wrote it, and a
// drop removes only the record of the ID it names.
func TestScaleSetRecordsRoundTrip(t *testing.T) {
	st := openStore(t)
	recs := scaleSetRecords{st}
	at := time.Date(2026, 11, 17, 6, 0, 0, 0, time.UTC)
	sets := []github.ScaleSet{{Scope: "acme/app", Profile: "small", ID: 7}, {Scope: "acme/web", Profile: "large", ID: 9}}
	if err := recs.RecordScaleSets(t.Context(), sets, at); err != nil {
		t.Fatal(err)
	}
	got, err := recs.ScaleSets(t.Context())
	if err != nil || !slices.Equal(got, sets) {
		t.Errorf("ScaleSets() = %v, %v; want %v", got, err, sets)
	}
	stored, err := st.ScaleSets(t.Context())
	if err != nil || len(stored) != 2 || !stored[0].EnsuredAt.Equal(at) {
		t.Errorf("the store holds %+v, %v; want each ensured at %v", stored, err, at)
	}
	if err := recs.DropScaleSet(t.Context(), github.ScaleSet{Scope: "acme/app", Profile: "small", ID: 8}, at); err != nil {
		t.Fatal(err)
	}
	if err := recs.DropScaleSet(t.Context(), sets[1], at); err != nil {
		t.Fatal(err)
	}
	if got, err := recs.ScaleSets(t.Context()); err != nil || !slices.Equal(got, sets[:1]) {
		t.Errorf("ScaleSets() after the drops = %v, %v; want %v", got, err, sets[:1])
	}
}

func TestRouteRecordsRoundTrip(t *testing.T) {
	st := openStore(t)
	recs := routeRecords{st}
	at := time.Date(2026, 11, 17, 6, 0, 0, 0, time.UTC)
	rt := pool.Route{Repo: "acme/app", Variable: "MANADE_RUNNER", Value: "small"}
	if err := recs.RecordRoute(t.Context(), rt, at); err != nil {
		t.Fatal(err)
	}
	got, err := recs.Routes(t.Context())
	if err != nil || !slices.Equal(got, []pool.Route{rt}) {
		t.Errorf("Routes() = %v, %v; want %v", got, err, rt)
	}
	stored, err := st.Routes(t.Context())
	if err != nil || len(stored) != 1 || !stored[0].WrittenAt.Equal(at) {
		t.Errorf("the store holds %+v, %v; want it written at %v", stored, err, at)
	}
}

// A host with no connection answers a nil interface, which the pool reads
// as disconnected.
func TestHostLinksOfAnUnconnectedHost(t *testing.T) {
	api, ok := hostLinks{srv: hostlink.NewServer(&hostlink.ServerOptions{Log: slog.New(slog.DiscardHandler)})}.Host("default")
	if ok || api != nil {
		t.Errorf("Host(default) = %v, %v; want nil and false", api, ok)
	}
}

// Every host of the settings has the section the pool delivers it, under the
// hash the host will report for it.
func TestPoolSettingsHoldEachHostsSection(t *testing.T) {
	s, err := poolSettings(config.Defaults(), &served{revision: 3}, stops{})
	if err != nil {
		t.Fatal(err)
	}
	if s.Revision != 3 || len(s.Config.Hosts) == 0 || len(s.Sections) != len(s.Config.Hosts) {
		t.Fatalf("revision %d with %d hosts and %d sections", s.Revision, len(s.Config.Hosts), len(s.Sections))
	}
	for i := range s.Config.Hosts {
		name := s.Config.Hosts[i].Name
		sec := s.Sections[name]
		if hash, err := sec.Body.Hash(); err != nil || hash != sec.Hash || sec.Body.Revision != 3 {
			t.Errorf("section of %s = %+v; its settings hash to %s, %v", name, sec, hash, err)
		}
		if _, err := config.ParsePart(&config.Self{Name: name}, sec.Body.Settings); err != nil {
			t.Errorf("%s refuses its section: %v", name, err)
		}
	}
}

// A host whose block list this version cannot read gets no settings, so it takes no
// job with a wider network than somebody chose; the others go on.
func TestAHostWithAFieldThatWasLostGetsNoSettings(t *testing.T) {
	for path, want := range map[string]int{"hosts[nas].network.dns": 1, "hosts[nas].network.egress.block6[0]": 1, "hosts[nas].room": 1, "installation.host_address": 0, "profiles[default].container.pids": 2} {
		set := config.Defaults()
		h := set.Hosts["default"]
		h.DNS = nil // what the field that was lost has now
		set.Hosts["nas"] = h
		st := &settings.State{Settings: set, Lost: []config.Finding{config.Unread(path, errcode.FieldMalformed)}}
		log := &syncBuffer{}
		s, err := poolSettings(set, &served{}, stoppedBy(st, slog.New(slog.NewTextHandler(log, nil))))
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(log.String(), path); n != 2-min(want, 1) {
			t.Errorf("%s is logged %d times, want once for each host:\n%s", path, n, log)
		}
		if _, ok := s.Sections["nas"]; len(s.Sections) != want || ok != (want == 2) || len(s.Config.Hosts) != 2 {
			t.Errorf("%s: %d of %d hosts have settings, nas %t; want %d", path, len(s.Sections), len(s.Config.Hosts), ok, want)
		}
	}
}

// A profile that could get out of its host's job rules is in no part and in
// nothing the pool serves, whatever let it into the settings, and the log
// names it. One whose number is only too large keeps running.
func TestAProfileARuleStopsRunsNowhere(t *testing.T) {
	set := config.Defaults()
	escapes, long := set.Profiles["default"], set.Profiles["default"]
	escapes.Access, escapes.Privileged, long.MaxLifetime = []string{"github:1"}, true, config.MillisOf(144*time.Hour)
	set.Profiles["escapes"], set.Profiles["long"] = escapes, long
	set.Installation.HostAddress = "cp.example"
	log := &syncBuffer{}
	s, err := poolSettings(set, &served{}, stoppedBy(&settings.State{Settings: set}, slog.New(slog.NewTextHandler(log, nil))))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Config.Profile("escapes"); ok || strings.Contains(string(s.Sections["default"].Body.Settings), "escapes") {
		t.Errorf("the pool serves it: %s", s.Sections["default"].Body.Settings)
	}
	if _, ok := s.Config.Profile("long"); !ok || !strings.Contains(string(s.Sections["default"].Body.Settings), "long") {
		t.Error("the pool leaves out a profile no rule stops")
	}
	for _, want := range []string{
		`level=ERROR msg=settings.profile.invalid detail="the profile runs nowhere until its settings are repaired" profile=escapes finding="profiles[escapes].container.privileged: needs_open_host"`,
		`level=ERROR msg=settings.host.invalid detail="the host takes no job until its settings are repaired" finding="installation.host_address: pattern"`,
		`level=WARN msg=settings.value.outside detail="the setting is outside what this version takes, so somebody should look at it" finding="profiles[long].container.max_lifetime_ms: range"`,
	} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("the log lacks %s:\n%s", want, log)
		}
	}
}
