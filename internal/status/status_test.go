package status

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/go/core/filesafe"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/backup"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/store"
)

var at = time.Date(2026, 12, 29, 4, 0, 0, 0, time.UTC)

// well is a manade with one machine, one kind of job and one repository, and nothing
// wrong.
func well() *Facts {
	set := config.Defaults()
	set.Hosts, set.Profiles = map[string]config.Host{"nas": config.NewHost()}, map[string]config.Profile{"small": config.NewProfile()}
	return &Facts{
		Known: &store.Overview{
			Pins: map[string]store.Pin{"nas": {}}, Joins: map[string]time.Time{},
			Settings: &settings.State{Settings: set}, Credentials: []store.Credential{{Key: "home"}},
			Accounts: []store.Account{{Credential: "home", ID: 5, Name: "alice"}},
			Serves:   []serving.Row{{Profile: "small", Account: 5, Repository: 12}},
		},
		Files: map[string]sqlitestore.State{"manade": {Bytes: 1, DiskBytes: 1 << 40}},
		Reach: map[string]*filesafe.Reach{"data": nil, "store": nil},
		Certs: &httpserver.CertFacts{},
		Pool: pool.Snapshot{
			At: at, Booted: true,
			Ends: map[string]time.Time{"2.337.0": time.Now().Add(-time.Hour), "2.338.2": time.Now().Add(48 * 24 * time.Hour), "2.339.0": time.Now().Add(50 * 24 * time.Hour)},
			Hosts: []pool.HostView{{
				Host: "nas", State: pool.HostReady, StateSince: at, Accepting: true, Serving: true, Profiles: []string{"small"},
				Status: &hostapi.Status{Section: hostapi.SectionStatus{State: hostapi.SectionRunning}, Profiles: []hostapi.ProfileStatus{{Name: "small", Ready: true}}},
			}},
			Scopes: []pool.ScopeStatus{{Scope: "repo/5/12", Serving: true}},
			Repos:  []pool.RepoStatus{{Repo: "repo/5/12", Route: pool.RouteStatus{State: "set"}}},
		},
	}
}

func TestTheListOfCodesIsWhole(t *testing.T) {
	t.Parallel()
	if err := Codes.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, name := range slices.Concat(sqlitestore.Conditions(), backup.Conditions()) {
		if !slices.Contains(Codes.Names(), name) {
			t.Errorf("the store's %s is not in the list", name)
		}
	}
}

// Each fault is one condition, with its facts as the list declares them, and nothing
// else.
func TestWhatIsWrong(t *testing.T) {
	t.Parallel()
	host := func(f *Facts) *pool.HostView { return &f.Pool.Hosts[0] }
	off := func(f *Facts) {
		h := host(f)
		h.State, h.Status, h.Serving = pool.HostState(pool.HostDisconnected), nil, false
	}
	const noneReady = " profile_not_ready:small:no_host_ready"
	beside := func(f *Facts, reason hostapi.Reason) { // a second machine that has it for the kind
		f.Pool.Hosts = append(f.Pool.Hosts, f.Pool.Hosts[0])
		f.Pool.Hosts[1].Host = "pi"
		f.Pool.Hosts[1].Status = &hostapi.Status{Section: hostapi.SectionStatus{State: hostapi.SectionRunning}, Profiles: []hostapi.ProfileStatus{{Name: "small", Reason: reason}}}
		f.Known.Pins["pi"] = store.Pin{}
	}
	large := func(f *Facts, memory config.Amount) {
		p := f.Known.Settings.Settings.Profiles["small"]
		p.MilliCPUs, p.Memory = 2000, memory
		f.Known.Settings.Settings.Profiles["small"] = p
	}
	needs := func(f *Facts, a config.Architecture) {
		p := f.Known.Settings.Settings.Profiles["small"]
		p.Architecture = a
		f.Known.Settings.Settings.Profiles["small"] = p
	}
	for name, tc := range map[string]struct {
		do   func(*Facts)
		want string
	}{
		"nothing":                     {func(*Facts) {}, ""},
		"a machine is gone":           {off, "host_disconnected:nas:"},
		"a paused machine is off":     {func(f *Facts) { off(f); host(f).Accepting = false }, ""},
		"a machine that is to come":   {func(f *Facts) { off(f); clear(f.Known.Pins); f.Known.Joins["nas"] = at }, "" + noneReady},
		"a machine that is made anew": {func(f *Facts) { off(f); f.Known.Joins["nas"] = at }, "host_disconnected:nas:"},
		"before the pool has tried":   {func(f *Facts) { off(f); f.Pool.Booted, f.Pool.Scopes[0].Serving = false, false }, ""},
		"a check that did not pass": {func(f *Facts) {
			h := host(f)
			h.State, h.Detail, h.ProbeFailed, h.Serving = pool.HostState(pool.HostUnproved), "check_not_passed", true, false
		}, "host_test_failed:nas:check_not_passed"},
		"a paused machine beside one without the image": {func(f *Facts) {
			f.Pool.Hosts = append(f.Pool.Hosts, f.Pool.Hosts[0])
			f.Pool.Hosts[1].Host = "pi"
			f.Pool.Hosts[1].Status = &hostapi.Status{Section: hostapi.SectionStatus{State: hostapi.SectionRunning}, Profiles: []hostapi.ProfileStatus{{Name: "small", Reason: "pulling"}}}
			f.Known.Pins["pi"] = store.Pin{}
			off(f)
			host(f).Accepting = false
		}, " profile_not_ready:small:pulling"},
		"a paused machine beside one of another kind": {func(f *Facts) {
			f.Pool.Hosts = append(f.Pool.Hosts, f.Pool.Hosts[0])
			f.Pool.Hosts[1].Host = "pi"
			f.Pool.Hosts[1].Status = &hostapi.Status{Architecture: "arm64", Section: hostapi.SectionStatus{State: hostapi.SectionRunning}, Profiles: []hostapi.ProfileStatus{{Name: "small", Reason: "other_architecture"}}}
			f.Pool.Hosts[1].Seen = f.Pool.Hosts[1].Status
			f.Known.Pins["pi"] = store.Pin{}
			needs(f, "amd64")
			off(f)
			host(f).Accepting = false
		}, ""},
		"no machine of the kind that the jobs need": {func(f *Facts) {
			host(f).Seen = &hostapi.Status{Architecture: "arm64"}
			needs(f, "amd64")
		}, " profile_not_ready:small:other_architecture"},
		"a machine that cannot hold the limit beside one without the image": {func(f *Facts) {
			beside(f, "image_missing")
			host(f).Status.Profiles = []hostapi.ProfileStatus{{Name: "small", Reason: "disk_limit_unsupported"}}
		}, " profile_not_ready:small:image_missing"},
		"a paused machine beside one that cannot hold the limit": {func(f *Facts) {
			beside(f, "disk_limit_unsupported")
			host(f).Accepting = false
		}, ""},
		"a machine that is gone beside one that cannot hold the limit": {func(f *Facts) {
			beside(f, "swap_limit_unsupported")
			off(f)
		}, "host_disconnected:nas:"},
		"no machine that holds the limit": {func(f *Facts) {
			beside(f, "swap_limit_unsupported")
			host(f).Status.Profiles = []hostapi.ProfileStatus{{Name: "small", Reason: "disk_limit_unsupported"}}
		}, " profile_not_ready:small:disk_limit_unsupported"},
		"a machine with a warning beside one without the image": {func(f *Facts) {
			f.Pool.Hosts = append(f.Pool.Hosts, f.Pool.Hosts[0])
			f.Pool.Hosts[1].Host = "pi"
			f.Pool.Hosts[1].Status = &hostapi.Status{Section: hostapi.SectionStatus{State: hostapi.SectionRunning}, Profiles: []hostapi.ProfileStatus{{Name: "small", Reason: "pulling"}}}
			f.Known.Pins["pi"] = store.Pin{}
			host(f).WaitedFor = 2
		}, "host_waits_for_jobs:nas:2"},
		"a check that has not run": {func(f *Facts) { h := host(f); h.State, h.Serving = pool.HostState(pool.HostUnproved), false }, "" + noneReady},
		"a machine without a limit on its memory": {func(f *Facts) {
			h := host(f)
			h.State, h.Detail, h.Serving = pool.HostState(pool.HostNotReady), pool.DetailCapacityOverLimits, false
			h.Status.Limits.CPUSet, h.Capacity = "0-3", &pool.Resources{MilliCPUs: 4000}
		}, "host_without_memory_limit:nas:"},
		"a paused machine without a limit on its memory": {func(f *Facts) {
			h := host(f)
			h.Accepting, h.Serving, h.Status.Limits.CPUSet = false, false, "0-3"
		}, ""},
		"a kernel that holds no job to two limits": {func(f *Facts) {
			host(f).Status.Limits.Unenforced = []hostapi.Limit{hostapi.LimitPIDs, hostapi.LimitSwap}
		}, "host_limits_not_enforced:nas:pids swap"},
		"a kernel that lacks a limit, without the image": {func(f *Facts) {
			host(f).Status.Limits.Unenforced = []hostapi.Limit{hostapi.LimitSwap}
			host(f).Status.Profiles = []hostapi.ProfileStatus{{Name: "small", Reason: "pulling"}}
		}, "host_limits_not_enforced:nas:swap profile_not_ready:small:pulling"},
		"a kind that is too large for every machine": {func(f *Facts) {
			beside(f, "")
			f.Pool.Hosts[1].Status.Profiles[0].Ready = true
			large(f, 6<<30)
			f.Pool.Hosts[0].Capacity, f.Pool.Hosts[1].Capacity = &pool.Resources{MilliCPUs: 4000, Memory: 5 << 30}, &pool.Resources{MilliCPUs: 1000, Memory: 8 << 30}
		}, " profile_not_ready:small:too_large"},
		"a kind that is too large for the only machine with its processor": {func(f *Facts) {
			host(f).Seen = &hostapi.Status{Architecture: "arm64"}
			beside(f, "")
			f.Pool.Hosts[1].Seen = &hostapi.Status{Architecture: "amd64"}
			large(f, 6<<30)
			needs(f, "amd64")
			f.Pool.Hosts[1].Capacity = &pool.Resources{MilliCPUs: 4000, Memory: 5 << 30}
		}, " profile_not_ready:small:too_large"},
		"a kind that is too large for one machine": {func(f *Facts) {
			beside(f, "pulling")
			large(f, 6<<30)
			f.Pool.Hosts[0].Capacity, f.Pool.Hosts[1].Capacity = &pool.Resources{MilliCPUs: 4000, Memory: 5 << 30}, &pool.Resources{MilliCPUs: 4000, Memory: 8 << 30}
		}, " profile_not_ready:small:pulling"},
		"a machine that has not said what it has": {func(f *Facts) { large(f, 6<<30) }, ""},
		"too much room": {func(f *Facts) {
			h := host(f)
			h.State, h.Detail = pool.HostState(pool.HostNotReady), pool.DetailCapacityOverLimits
		}, "host_room_too_large:nas:"},
		"settings refused": {func(f *Facts) {
			host(f).Status.Section = hostapi.SectionStatus{State: hostapi.SectionRefused, Refused: &hostapi.SectionRefusal{At: at}}
		}, "host_settings_not_applied:nas:section_refused"},
		"settings that failed": {func(f *Facts) {
			host(f).Status.Section = hostapi.SectionStatus{State: hostapi.SectionEgressFailed, FailedAt: at}
		}, "host_settings_not_applied:nas:egress_change_failed"},
		"a folder for all": {func(f *Facts) {
			f.Reach["store"] = &filesafe.Reach{Kind: filesafe.ReachDir, Principals: filesafe.PrincipalOtherBits | filesafe.PrincipalGroupBits}
		}, "data_reach_wide:store:folder:other"},
		"a folder for everyone by a list": {func(f *Facts) {
			f.Reach["store"] = &filesafe.Reach{Kind: filesafe.ReachDir, Principals: filesafe.PrincipalEveryone}
		}, "data_reach_wide:store:folder:acl_everyone"},
		"a folder that nobody can judge": {func(f *Facts) { f.Reach["store"] = &filesafe.Reach{Kind: filesafe.ReachUnproven} }, "data_reach_wide:store:folder:unproven"},
		"a folder for a group": {func(f *Facts) {
			f.Reach["store"] = &filesafe.Reach{Kind: filesafe.ReachDir, Principals: filesafe.PrincipalGroupBits}
		}, ""},
		"a change that waits": {func(f *Facts) { host(f).WaitedFor = 2 }, "host_waits_for_jobs:nas:2"},
		"a certificate not renewed": {func(f *Facts) {
			host(f).Status.Link = hostapi.LinkStatus{CertificateNotAfter: at, RenewalFailure: &hostapi.LinkFailure{At: at}}
		}, "host_certificate_not_renewed:nas:2026-12-29T04:00:00Z"},
		"a machine's lost setting": {func(f *Facts) {
			f.Known.Settings.Lost = []config.Finding{config.Unread("hosts[nas].network.dns", "unread")}
		}, "host_stopped:nas:1 settings_unreadable::1"},
		"a kind's lost setting": {func(f *Facts) {
			f.Known.Settings.Lost = []config.Finding{config.Unread("profiles[small].image", "unread")}
		}, "profile_stopped:small:1 settings_unreadable::1"},
		"a kind whose image comes": {func(f *Facts) {
			host(f).Status.Profiles = []hostapi.ProfileStatus{{Name: "small", Reason: hostapi.ReasonPulling}}
		}, "profile_not_ready:small:pulling"},
		"a runner that is new enough": {func(f *Facts) { host(f).Status.Profiles[0].Runner = "2.339.0" }, ""},
		"the newest runner":           {func(f *Facts) { host(f).Status.Profiles[0].Runner = "2.339.1" }, ""},
		"a runner that is too old":    {func(f *Facts) { host(f).Status.Profiles[0].Runner = "2.338.2" }, "runner_outdated:small:2.338.2"},
		"an old runner on two machines": {func(f *Facts) {
			host(f).Status.Profiles[0].Runner = "2.338.2"
			f.Pool.Hosts = append(f.Pool.Hosts, f.Pool.Hosts[0])
			f.Pool.Hosts[1].Host = "pi"
			f.Pool.Hosts[1].Status = &hostapi.Status{Section: hostapi.SectionStatus{State: hostapi.SectionRunning}, Profiles: []hostapi.ProfileStatus{{Name: "small", Ready: true, Runner: "2.337.0"}}}
			f.Known.Pins["pi"] = store.Pin{}
		}, "runner_outdated:small:2.337.0"},
		"an old runner of another kind": {func(f *Facts) {
			host(f).Status.Profiles = append(host(f).Status.Profiles, hostapi.ProfileStatus{Name: "other", Ready: true, Runner: "2.337.0"})
		}, ""},
		"an old runner of a kind that nobody uses": {func(f *Facts) {
			host(f).Status.Profiles[0].Runner, f.Known.Serves = "2.337.0", nil
		}, ""},
		"an old runner on a paused machine": {func(f *Facts) {
			host(f).Status.Profiles[0].Runner, host(f).Accepting = "2.337.0", false
		}, ""},
		"a kind that no machine runs":  {func(f *Facts) { host(f).Profiles = nil }, "profile_not_ready:small:no_host"},
		"a kind that nobody uses":      {func(f *Facts) { host(f).Profiles, f.Known.Serves = nil, nil }, ""},
		"an account that lost its key": {func(f *Facts) { f.Known.Accounts[0].Credential = "" }, "account_without_key:5:"},
		"one that nobody needs":        {func(f *Facts) { f.Known.Accounts[0].Credential, f.Known.Serves = "", nil }, ""},
		"a queue that cannot be read": {func(f *Facts) {
			f.Pool.Repos[0].UnreadSince, f.Pool.Repos[0].ReadAt = at.Add(-time.Hour), at.Add(-time.Hour)
		}, "queue_unread:12:2026-12-29T03:00:00Z"},
		"one that failed just now":  {func(f *Facts) { f.Pool.Repos[0].UnreadSince = at.Add(-time.Minute) }, ""},
		"for a moment after a save": {func(f *Facts) { f.Known.Settings.Revision, f.Pool.Hosts[0].Profiles = 2, nil }, ""},
		"no key":                    {func(f *Facts) { f.Known.Credentials, f.Known.Accounts = nil, nil }, "no_connection::"},
		"a key that ended":          {func(f *Facts) { f.Known.Credentials[0].Problem, f.Known.Accounts[0].Problem = "refused", "refused" }, "connection_unusable:home:refused"},
		"a key that serves nobody":  {func(f *Facts) { f.Known.Credentials[0].Problem = "accounts_have_a_key" }, "connection_unused:home:accounts_have_a_key"},
		"GitHub did not answer":     {func(f *Facts) { f.Known.Credentials[0].Problem = "instance_unreachable" }, "connection_unread:home:instance_unreachable"},
		"not for one account":       {func(f *Facts) { f.Known.Accounts[0].Problem = "rate_limited" }, "connection_unread:home:rate_limited"},
		"one account not read and another suspended": {func(f *Facts) {
			f.Known.Accounts[0].Problem = "rate_limited"
			f.Known.Accounts = append(f.Known.Accounts, store.Account{ID: 6, Credential: "home", Problem: "installation_suspended"})
		}, "account_unreadable:6:installation_suspended connection_unread:home:rate_limited"},
		"no answer beside an account that is suspended": {func(f *Facts) {
			f.Known.Credentials[0].Problem, f.Known.Accounts[0].Problem = "unread", "installation_suspended"
		}, "account_unreadable:5:installation_suspended connection_unread:home:unread"},
		"an account out of reach": {func(f *Facts) { f.Known.Accounts[0].Problem = "not_reached" }, "account_unreadable:5:not_reached"},
		"rights that the App lacks": {func(f *Facts) {
			f.Known.Accounts[0].Missing = []string{"administration:write", "actions_variables:write"}
		}, "account_rights_missing:5:administration:write actions_variables:write"},
		"a repository with no runner":    {func(f *Facts) { f.Pool.Scopes[0] = pool.ScopeStatus{Scope: "repo/5/12", Detail: "public"} }, "place_not_served:repository:12:public"},
		"an organization with no runner": {func(f *Facts) { f.Pool.Scopes[0] = pool.ScopeStatus{Scope: "org/7/small", Detail: "ensure_failed"} }, "place_not_served:organization:7:small:ensure_failed"},
		"a place that is not tried yet": {func(f *Facts) {
			f.Pool.Scopes[0] = pool.ScopeStatus{Scope: "repo/5/12", Detail: pool.DetailVisibilityUnproved, Pending: true}
		}, ""},
		"first settings refused": {func(f *Facts) {
			host(f).Status.Section = hostapi.SectionStatus{State: hostapi.SectionWaiting, Refused: &hostapi.SectionRefusal{At: at}}
		}, "host_settings_not_applied:nas:section_refused"},
		"settings that nobody has confirmed": {func(f *Facts) { f.Known.Settings.Waits = []settingsapi.Effect{settingsapi.Deletes, settingsapi.Starts} }, "settings_unconfirmed::"},
		"days that nobody has confirmed":     {func(f *Facts) { f.Known.Settings.Waits = []settingsapi.Effect{settingsapi.Deletes} }, "history_unconfirmed::"},
		"a place whose key is gone": {func(f *Facts) {
			f.Pool.Scopes[0] = pool.ScopeStatus{Scope: "repo/5/12", Detail: pool.DetailNotConnected}
		}, ""},
		"jobs that no kind takes": {func(f *Facts) {
			for _, w := range []pool.Waiting{{Reason: pool.JobNoProfile, Created: at.Add(-time.Hour)}, {Reason: pool.JobProfileRefuses, Created: at.Add(-11 * time.Minute)}, {Reason: pool.JobNoProfile, Created: at}, {Reason: pool.JobStarting, Created: at.Add(-time.Hour)}} {
				w.Repo = "repo/5/12"
				f.Pool.Waiting = append(f.Pool.Waiting, w)
			}
		}, "jobs_without_profile:12:2"},
		"a name that is taken": {func(f *Facts) {
			f.Pool.Scopes[0] = pool.ScopeStatus{Scope: "org/7/small", Detail: pool.DetailNameTaken, Taken: []pool.TakenName{{Profile: "small", ID: 9, Group: true}}}
		}, "name_taken:organization:7:small:runner_group"},
		"a variable that may not be set": {func(f *Facts) { f.Pool.Repos[0].Route.State = pool.RouteForbidden }, "runner_variable_not_set:12:forbidden"},
		"a full store":                   {func(f *Facts) { f.Files["manade"] = sqlitestore.State{Bytes: 100, MaxBytes: 100, DiskBytes: 1 << 40} }, "store_limit_reached:manade:100"},
		"a folder of backups that is gone": {func(f *Facts) {
			f.Backups = backup.State{Conditions: []string{backup.CondFolderGone, backup.CondLate}, Files: map[string]backup.FileState{"manade": {LastGood: at.Add(time.Hour)}, "accounts": {LastGood: at}}}
		}, "backup_folder_gone::2026-12-29T04:00:00Z backup_late::2026-12-29T04:00:00Z"},
		"a first backup that failed": {func(f *Facts) {
			f.Backups = backup.State{Conditions: []string{backup.CondFailed, backup.CondOldStay}, Files: map[string]backup.FileState{"manade": {LastGood: at}, "accounts": {}}}
		}, "backup_failed::0001-01-01T00:00:00Z backup_old_stay::0001-01-01T00:00:00Z"},
		"a listener that is closed": {func(f *Facts) { f.ListenerDown = true }, "host_listener_down::"},
		"an API that is closed":     {func(f *Facts) { f.APIClosed = true }, "api_closed::"},
		"certificates near their end": {func(f *Facts) {
			f.Certs = &httpserver.CertFacts{RootFinalWindowSince: at, RootNotAfter: at, ReissueFailedSince: at}
		}, "tls_reissue_failed:: tls_root_expiring::2026-12-29T04:00:00Z"},
		"a certificate from outside that is of no use": {func(f *Facts) {
			f.Certs = &httpserver.CertFacts{FilesFailedSince: at, FilesError: &httpserver.CertFilesError{File: httpserver.CertFileKey, Reason: httpserver.CertFilesMismatch}, FilesExpiringSince: at, FilesNotAfter: at}
		}, "tls_files_expiring::2026-12-29T04:00:00Z tls_files_failing::key"},
		"a damaged file":                  {func(f *Facts) { f.Files["manade"] = sqlitestore.State{Bytes: 1, DiskBytes: 1 << 40, DamagedSince: at} }, "store_damaged:manade:"},
		"an API that has no certificates": {func(f *Facts) { f.Certs = nil }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := well()
			tc.do(f)
			w := &Watch{Read: func(context.Context) (*Facts, error) { return f, nil }}
			got, err := w.Now(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			text := ""
			for i := range got {
				if err := Codes.Check(got[i]); err != nil {
					t.Error(err)
				}
				text += " " + got[i].Code + ":" + got[i].ID + ":" + first(got[i])
			}
			if text != " "+tc.want && text != tc.want {
				t.Errorf("%q, want %q", text, tc.want)
			}
		})
	}
}

// Whoever hears of an old runner hears when GitHub sends it no more jobs.
func TestWhenGitHubSendsAnOldRunnerNothingMore(t *testing.T) {
	t.Parallel()
	f, ends := well(), time.Now().UTC().Truncate(time.Second).Add(24*time.Hour)
	f.Pool.Hosts[0].Status.Profiles[0].Runner, f.Pool.Ends = "2.338.2", map[string]time.Time{"2.338.2": ends}
	got, err := (&Watch{Read: func(context.Context) (*Facts, error) { return f, nil }}).Now(t.Context())
	if err != nil || len(got) != 1 {
		t.Fatalf("%+v, %v", got, err)
	}
	if at, _ := got[0].Facts.Instant("not_after_at"); !at.Equal(ends) || time.Since(got[0].Since) > time.Minute {
		t.Errorf("%+v ends at %v, want %v, and since now", got[0], at, ends)
	}
}

// first is the first fact that c's code declares, or who can get at a folder.
func first(c health.Condition) string {
	if s, ok := c.Facts.Text("grant"); ok {
		return s
	}
	i := slices.IndexFunc(Codes, func(k health.Code) bool { return k.Name == c.Code })
	if len(Codes[i].Facts) == 0 {
		return ""
	}
	name := Codes[i].Facts[0].Name
	if s, ok := c.Facts.Text(name); ok {
		return s
	}
	if n, ok := c.Facts.Number(name); ok {
		return fmt.Sprint(n)
	}
	at, _ := c.Facts.Instant(name)
	return at.Format(time.RFC3339)
}

// The metric has each code with each thing that is there, also while nothing is wrong, so
// that a rule sees it begin and end.
func TestTheSeriesOfTheMetric(t *testing.T) {
	t.Parallel()
	f := well()
	f.Pool.Scopes = append(f.Pool.Scopes, pool.ScopeStatus{Scope: "org/7/small", Serving: true})
	w := &Watch{Read: func(context.Context) (*Facts, error) { return f, nil }}
	read := func() (all, on []string) {
		t.Helper()
		wrong, things := w.All(t.Context())
		for i := range wrong {
			if err := Codes.Check(wrong[i]); err != nil {
				t.Error(err)
			}
		}
		for _, c := range Codes.Series(wrong, things) {
			all = append(all, c.Code+" "+c.ID)
			if c.Active {
				on = append(on, c.Code+" "+c.ID)
			}
		}
		return all, on
	}
	all, on := read()
	if len(on) != 0 {
		t.Errorf("%q are wrong, want nothing", on)
	}
	for _, want := range []string{
		"host_disconnected nas", "profile_not_ready small", "connection_unusable home", "account_without_key 5", "queue_unread 12", "place_not_served repository:12", "name_taken repository:12:small", "name_taken organization:7:small", "place_not_served organization:7:small",
		"store_limit_reached manade", "data_reach_wide store:folder", "data_reach_wide data:folder", "no_connection ",
	} {
		if !slices.Contains(all, want) {
			t.Errorf("no series %q among %q", want, all)
		}
	}
	for _, c := range Codes {
		if c.Subject == "trusted_proxy" || c.Subject == "host_entry" { // which only its library knows
			continue
		}
		if !slices.ContainsFunc(all, func(s string) bool { return strings.HasPrefix(s, c.Name+" ") }) {
			t.Errorf("no series of %s", c.Name)
		}
	}
	if slices.Contains(all, "name_taken repository:12") {
		t.Error("a series that can never be 1")
	}
	f.Pool.Hosts[0].State, f.Pool.Hosts[0].Status = pool.HostState(pool.HostDisconnected), nil
	f.Pool.Scopes[0].Taken = []pool.TakenName{{Profile: "small", ID: 9}}
	if _, on = read(); !slices.Equal(on, []string{"host_disconnected nas", "name_taken repository:12:small"}) {
		t.Errorf("%q are wrong", on)
	}
	f.Reach["data"] = &filesafe.Reach{Kind: filesafe.ReachUnproven}
	if _, on = read(); !slices.Contains(on, "data_reach_wide data:folder") {
		t.Errorf("%q are wrong with a folder that nobody can judge", on)
	}
	f.Reach["data"] = nil
	if all, on = read(); slices.Contains(on, "data_reach_wide data:folder") || !slices.Contains(all, "data_reach_wide data:folder") {
		t.Errorf("%q are wrong with a folder that is private again", on)
	}
	w.Read = func(context.Context) (*Facts, error) { return nil, errors.New("test: the file is gone") }
	before := all
	if all, on = read(); !slices.Equal(on, []string{"host_disconnected nas", "name_taken repository:12:small", "store_unreadable "}) || !slices.Equal(all, before) {
		t.Errorf("%q are wrong with a store that cannot be read, want that and what was so before", on)
	}
	if first, _ := (&Watch{Read: w.Read}).All(t.Context()); len(first) != 1 || first[0].Code != string(codeStoreUnreadable) {
		t.Errorf("%+v are wrong with a store that nobody has read yet", first)
	}
}

// A condition that does not know since when it is there has the time at which it was
// first seen, anew once it was gone, and nobody has to ask for that.
func TestSinceWhen(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		var down, closed atomic.Bool
		down.Store(true)
		w := &Watch{Read: func(context.Context) (*Facts, error) {
			if closed.Load() {
				return nil, errors.New("closed")
			}
			f := well()
			f.ListenerDown = down.Load()
			return f, nil
		}}
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		go w.Run(ctx)
		synctest.Wait()
		began := time.Now().UTC()
		since := func() time.Time {
			t.Helper()
			all, err := w.Now(ctx)
			if err != nil || len(all) != 1 {
				t.Fatal(all, err)
			}
			return all[0].Since
		}
		time.Sleep(time.Hour)
		if got := since(); !got.Equal(began) {
			t.Errorf("since %v, want %v", got, began)
		}
		down.Store(false)
		time.Sleep(lookEvery)
		synctest.Wait()
		down.Store(true)
		if got := since(); !got.Equal(time.Now()) {
			t.Errorf("since %v, want now", got)
		}
		closed.Store(true)
		if _, err := w.Now(ctx); err == nil {
			t.Error("a store that cannot be read says that all is well")
		}
	})
}

// What was wrong by the pool stays so, since when it began, until the pool works by the
// newest settings: whoever is told must not hear at each save that it is over.
func TestWhatIsWrongOutlivesASave(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := well()
		w := &Watch{Read: func(context.Context) (*Facts, error) { return f, nil }}
		wrong := []pool.ScopeStatus{{Scope: "repo/5/12", Detail: "public"}}
		began := time.Now()
		for _, x := range []struct {
			what     string
			saved    uint64
			scopes   []pool.ScopeStatus
			want     int
			sinceNow bool
		}{
			{"at the beginning", 0, wrong, 1, false}, {"after a save", 1, nil, 1, false}, {"once the pool works by it", 0, nil, 0, false}, {"when it comes back", 0, wrong, 1, true},
		} {
			f.Known.Settings.Revision, f.Pool.Scopes = x.saved, x.scopes
			got, err := w.Now(t.Context())
			if x.sinceNow {
				began = time.Now()
			}
			if err != nil || len(got) != x.want || x.want == 1 && !got[0].Since.Equal(began) {
				t.Errorf("%s: %+v, %v; want %d since %v", x.what, got, err, x.want, began)
			}
			time.Sleep(time.Minute)
		}
	})
}
