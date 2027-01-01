package status

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cplieger/go/core/filesafe"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/backup"
	"github.com/cplieger/manade/internal/accounts"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/store"
)

// KeyFile is what is wrong with the key file at Path, without a Code for nothing.
type KeyFile struct {
	// Later is since when the store knows the key that is needed, for an older file.
	Later time.Time
	// Reason is why a file that is there cannot be used.
	Code, Path, Reason string
}

// Facts are what the conditions are derived from, all read at one time.
type Facts struct {
	Known *store.Overview
	// Files is how each file of the store is, by its name.
	Files map[string]sqlitestore.State
	// Reach is who besides manade's own user can get at each folder that holds data.
	Reach map[string]*filesafe.Reach
	// Backups is how the backups of the store stand.
	Backups backup.State
	// Ports are the conditions of the API's ports.
	Ports []health.Condition
	Pool  pool.Snapshot
	// ListenerDown says that machines on other computers should be able to connect and
	// cannot.
	ListenerDown bool
	// APIClosed says that nobody can sign in and no key works.
	APIClosed bool
	// KeyFile is what is wrong with the key file.
	KeyFile KeyFile
	// SignIn is what is wrong with the settings of the sign-in, and Unasked the codes that
	// nobody could ask for now.
	SignIn  []health.Condition
	Unasked []string
}

// Watch answers the conditions. It is safe for concurrent use.
type Watch struct {
	// Read reads the facts. With an error it answers what is known without the store.
	Read func(context.Context) (*Facts, error)
	// Said hears what each look of Run finds.
	Said *health.ConditionLog
	// began holds when each condition that does not know it itself was first there.
	began map[key]time.Time
	// judged is what was wrong by the pool when it last worked by the newest settings, and
	// things the ids when the store could last be read.
	judged conditions
	things map[string][]string
	known  health.LastKnown
	mu     sync.Mutex
	// looked is when a look of Run last ended, nil before the first.
	looked atomic.Pointer[time.Time]
}

type key struct{ code, id string }

// lookEvery is how often Run looks, and so how wrong the beginning of a condition can be.
const lookEvery = 15 * time.Second

// lookLease is how old the last look may be, on a disk that answers slowly too.
const lookLease = 2 * time.Minute

// saidEvery is how often one that stands is written again. The LogQL rules read ranges of 25
// minutes, so one line that is lost ends no alert.
const saidEvery = 10 * time.Minute

// NewLog writes into log when a condition begins, changes and ends, and its Checks are those
// of /healthz. log is nil for slog.Default().
func NewLog(log *slog.Logger) *health.ConditionLog {
	said, _ := health.NewConditionLog(Codes, health.ConditionLogOptions{Logger: log, Detail: Detail, Repeat: saidEvery}) // it refuses only a Repeat below 0
	return said
}

// Run looks again and again until ctx ends, so that a condition's beginning does not wait
// for somebody to ask.
func (w *Watch) Run(ctx context.Context) {
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	for first := true; ; first = false {
		wrong, _ := w.Now(ctx)
		if first { // a start still opens its ports then, and the machines connect
			wrong = slices.DeleteFunc(wrong, func(c health.Condition) bool { return !c.Unhealthy && !strings.HasPrefix(c.Code, "key_file_") })
		}
		if ctx.Err() == nil {
			w.Said.Record(wrong)
		}
		now := time.Now()
		w.looked.Store(&now)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Healthy reports false before the first look of Run has ended and while a later one hangs,
// since what Said holds is no answer then.
func (w *Watch) Healthy() bool {
	at := w.looked.Load()
	return at != nil && time.Since(*at) <= lookLease
}

// Now answers what is wrong, by code and id, and the ids of all things by what a code is
// about, so that the metric has a series for each. While the store cannot be read it answers
// that and what was so before: nobody could ask whether it is over.
func (w *Watch) Now(ctx context.Context) (wrong []health.Condition, things map[string][]string) {
	w.mu.Lock() // also while it reads: an older look must not end after a newer one
	defer w.mu.Unlock()
	f, err := w.Read(ctx)
	switch {
	case err == nil:
		wrong, w.things = w.found(f), f.things()
	case ctx.Err() != nil: // nobody waits for the answer
		wrong = w.known.Fill(nil, Codes.Names()...)
	default:
		wrong = w.unread(f, err)
	}
	return w.since(wrong), w.things
}

// found answers what is wrong by f.
func (w *Watch) found(f *Facts) []health.Condition {
	if !f.behind() { // else it may still be so, and whoever is told must not hear that it is over
		w.judged = byPool(f)
	}
	unasked := slices.Clone(f.Unasked)
	for _, s := range f.Files {
		unasked = append(unasked, s.Unasked...)
	}
	return w.known.Fill(append(derive(f), w.judged...), unasked...)
}

// unread answers what is wrong where the store cannot be read, for err: that, what f knows
// without it, and what was wrong before of all the rest.
func (w *Watch) unread(f *Facts, err error) []health.Condition {
	all := beside(f)
	all.add(codeStoreUnreadable, "", time.Time{})
	all[len(all)-1].Unhealthy = true // no job starts
	damaged := func(c health.Condition) bool { return c.Code == sqlitestore.CondDamaged && c.ID == store.File }
	if errors.Is(err, sqlitestore.ErrDamaged) && !slices.ContainsFunc(all, damaged) {
		all.add(sqlitestore.CondDamaged, store.File, time.Time{})
	}
	asked := slices.Concat(httpserver.ConditionCodes(), backup.ConditionCodes()).Names()
	if len(f.Files) > 0 {
		asked = append(asked, sqlitestore.ConditionCodes().Names()...)
	}
	// Only a read that works again says that the file is not damaged.
	unasked := []string{sqlitestore.CondDamaged}
	for _, s := range f.Files {
		unasked = append(unasked, s.Unasked...)
	}
	asked = slices.DeleteFunc(asked, func(code string) bool { return slices.Contains(unasked, code) })
	asked = append(asked, string(codeHostListenerDown), string(codeAPIClosed), health.KeyFileMissing().Name, health.KeyFileForeign().Name, health.KeyFileOlder().Name, health.KeyFileUnusable().Name, health.KeyFileGone().Name)
	return w.known.Fill(all, slices.DeleteFunc(Codes.Names(), func(code string) bool { return slices.Contains(asked, code) })...)
}

// since gives each of all that does not know it the time at which it was first there.
func (w *Watch) since(all []health.Condition) []health.Condition {
	slices.SortFunc(all, func(a, b health.Condition) int {
		return cmp.Or(strings.Compare(a.Code, b.Code), strings.Compare(a.ID, b.ID))
	})
	now, began := time.Now(), map[key]time.Time{}
	for i := range all {
		c, at := &all[i], key{all[i].Code, all[i].ID}
		if c.Since.IsZero() {
			c.Since = cmp.Or(w.began[at], now)
		}
		c.Since = c.Since.UTC().Truncate(time.Second)
		began[at] = c.Since
	}
	w.began = began
	return all
}

// things are the ids of what the settings name and the keys reach, by what a code is about.
func (f *Facts) things() map[string][]string {
	set, out := f.Known.Settings.Settings, map[string][]string{subjectFile: slices.Collect(maps.Keys(f.Files)), subjectSection: slices.Concat(f.Known.Settings.Sections, signin.Sections)}
	for name := range f.Reach {
		out[codeDataReach.Subject] = append(out[codeDataReach.Subject], folderID(name))
	}
	out[subjectHost], out[subjectProfile] = slices.Collect(maps.Keys(set.Hosts)), slices.Collect(maps.Keys(set.Profiles))
	for i := range f.Known.Credentials {
		out[subjectConnection] = append(out[subjectConnection], f.Known.Credentials[i].Key)
	}
	for i := range f.Known.Accounts {
		out[subjectAccount] = append(out[subjectAccount], strconv.FormatInt(f.Known.Accounts[i].ID, 10))
	}
	for i := range f.Pool.Repos {
		out[subjectRepository] = append(out[subjectRepository], repositoryID(f.Pool.Repos[i].Repo))
	}
	for i := range f.Pool.Scopes {
		sc := &f.Pool.Scopes[i]
		place := placeID(sc.Scope)
		out[subjectPlace] = append(out[subjectPlace], place)
		if place != PlaceOf(sc.Scope) { // an organization's, which names the kind
			out[subjectName] = append(out[subjectName], place)
			continue
		}
		for _, r := range f.Known.Serves {
			if repositoryID(sc.Scope) == strconv.FormatInt(r.Repository, 10) {
				out[subjectName] = append(out[subjectName], place+":"+r.Profile)
			}
		}
	}
	return out
}

// conditions collects them.
type conditions []health.Condition

// add adds one of the kind c, of the thing with id, and answers its facts. A zero since
// is one that nobody knows.
func (cs *conditions) add(c ConditionCode, id string, since time.Time) *health.Facts {
	i := slices.IndexFunc(Codes, func(k health.Code) bool { return k.Name == string(c) })
	*cs = append(*cs, health.Condition{Code: string(c), ID: id, Level: Codes[i].Level, Since: since})
	return &(*cs)[len(*cs)-1].Facts
}

// behind says that the pool has not tried yet what the settings say, at its start or for
// a moment after a save.
func (f *Facts) behind() bool {
	return !f.Pool.Booted || f.Pool.Revision != f.Known.Settings.Revision
}

// byPool answers what is wrong by how the pool works by the settings.
func byPool(f *Facts) conditions {
	cs, stopped := conditions{}, Stopped(f.Known)
	cs.profiles(f, stopped, f.excused(stopped))
	cs.places(&f.Pool)
	return cs
}

// excused are the machines that take no job for a reason that somebody knows: they are
// paused, or a condition of their own says it.
func (f *Facts) excused(stopped map[string][]config.Finding) map[string]bool {
	cs, out := conditions{}, map[string]bool{}
	cs.hosts(f)
	cs.settings(f.Known, stopped)
	for i := range cs {
		if at := slices.IndexFunc(Codes, func(k health.Code) bool { return k.Name == cs[i].Code }); Codes[at].Subject == subjectHost && cs[i].Code != string(codeHostLimits) {
			out[cs[i].ID] = true
		}
	}
	for i := range f.Pool.Hosts {
		if h := &f.Pool.Hosts[i]; !h.Accepting {
			out[h.Host] = true
		}
	}
	return out
}

// derive answers what else is wrong by f. A condition whose beginning f does not know has
// none.
func derive(f *Facts) conditions {
	cs, stopped := append(beside(f), f.Known.Settings.Unconfirmed...), Stopped(f.Known)
	cs.hosts(f)
	cs.gitHub(f.Known)
	cs.settings(f.Known, stopped)
	if f.Known.Settings.Held {
		cs.add(codeJobsHeld, "", time.Time{})
	}
	cs.folders(f.Reach)
	return cs
}

// beside answers what is wrong by what f knows without the store.
func beside(f *Facts) conditions {
	cs := conditions(slices.Concat(f.Ports, f.Backups.Conditions, f.SignIn))
	for _, s := range f.Files {
		cs = append(cs, s.Conditions...)
	}
	if k := f.KeyFile; k.Code != "" {
		facts := cs.add(ConditionCode(k.Code), "", time.Time{})
		facts.SetText("path", health.Text(k.Path))
		if k.Reason != "" {
			facts.SetText("reason", health.Text(k.Reason))
		}
		if !k.Later.IsZero() {
			facts.SetInstant("later_key_at", k.Later)
		}
	}
	if f.ListenerDown {
		cs.add(codeHostListenerDown, "", time.Time{})
	}
	if f.APIClosed {
		cs.add(codeAPIClosed, "", time.Time{})
		cs[len(cs)-1].Unhealthy = true // manade's own data does not open
	}
	return cs
}

// folders adds those that every user of the server can get at, or where nobody can tell. A
// group or a user that somebody has named is their choice.
func (cs *conditions) folders(reach map[string]*filesafe.Reach) {
	for name, r := range reach {
		if !r.Anyone() {
			continue
		}
		grant := health.Text("other")
		switch {
		case r.Kind == filesafe.ReachUnproven:
			grant = "unproven"
		case r.Principals&filesafe.PrincipalEveryone != 0:
			grant = "acl_everyone"
		}
		c := cs.add(ConditionCode(codeDataReach.Name), folderID(name), time.Time{})
		c.SetText("path_kind", "folder")
		c.SetText("grant", grant)
	}
}

func folderID(name string) string { return name + ":folder" }

func (cs *conditions) hosts(f *Facts) {
	for i := range f.Pool.Hosts {
		h := &f.Pool.Hosts[i]
		cs.idle(f, h)
		if h.WaitedFor > 0 {
			cs.add(codeHostWaits, h.Host, time.Time{}).SetNumber(factWaiting, float64(h.WaitedFor))
		}
		if h.Status != nil {
			cs.told(h.Host, h.Status)
		}
	}
}

// idle adds why h takes no job, where somebody can do something about it.
func (cs *conditions) idle(f *Facts, h *pool.HostView) {
	_, joined := f.Known.Pins[h.Host]
	coming := !f.Known.Joins[h.Host].IsZero() && !joined
	switch why := pool.HostReason(h.State); {
	case why == pool.HostDisconnected && h.Accepting && !coming && f.Pool.Booted:
		cs.add(codeHostDisconnected, h.Host, h.StateSince)
	case why == pool.HostUnproved && h.ProbeFailed:
		cs.add(codeHostTestFailed, h.Host, h.StateSince).SetText(factReason, health.Text(h.Detail))
	case h.Accepting && h.Status != nil && unlimited(h.Status):
		cs.add(codeHostMemory, h.Host, time.Time{})
	case why == pool.HostNotReady && h.Detail == pool.DetailCapacityOverLimits:
		cs.add(codeHostRoom, h.Host, h.StateSince)
	}
}

// told adds what the host name says of itself.
func (cs *conditions) told(name string, st *hostapi.Status) {
	switch s := &st.Section; {
	case s.Refused != nil: // also before its first settings
		cs.add(codeHostSettings, name, s.Refused.At).SetText(factReason, health.Text(hostapi.SectionRefused))
	case s.State == hostapi.SectionEgressFailed:
		cs.add(codeHostSettings, name, s.FailedAt).SetText(factReason, health.Text(s.State))
	}
	if n := len(st.Limits.Unenforced); n > 0 {
		names := make([]string, n)
		for i, l := range st.Limits.Unenforced {
			names[i] = string(l)
		}
		cs.add(codeHostLimits, name, time.Time{}).SetText(factLimits, health.Text(strings.Join(names, " ")))
	}
	if l := &st.Link; l.RenewalFailure != nil {
		cs.add(codeHostCertificate, name, l.RenewalFailure.At).SetInstant(factNotAfter, l.CertificateNotAfter)
	}
}

// unlimited reports that the machine's container has no limit on its memory. A cgroup that
// could not be read has no processors either.
func unlimited(st *hostapi.Status) bool { return st.Memory.Limit == 0 && st.Limits.CPUSet != "" }

func (cs *conditions) gitHub(o *store.Overview) {
	if len(o.Credentials) == 0 {
		cs.add(codeNoConnection, "", time.Time{})
	}
	said := cs.keys(o)
	for i := range o.Accounts {
		a := &o.Accounts[i]
		id := strconv.FormatInt(a.ID, 10)
		if a.Credential == "" && len(o.Credentials) > 0 && slices.ContainsFunc(o.Serves, func(r serving.Row) bool { return r.Account == a.ID && r.Leaving.IsZero() }) {
			cs.add(codeAccountNoKey, id, time.Time{})
		}
		if a.Problem != "" && !accounts.Unread(a.Problem) && said[a.Credential] != codeConnectionUnusable {
			cs.add(codeAccountUnreadable, id, time.Time{}).SetText(factReason, health.Text(a.Problem))
		}
		if len(a.Missing) > 0 {
			cs.add(codeAccountRightsMissing, id, time.Time{}).SetText(factRights, health.Text(strings.Join(a.Missing, " ")))
		}
	}
}

// keys adds what is wrong with each key, and answers what it said of which. An account that
// could not be read is told once for its key, with whatever number of them.
func (cs *conditions) keys(o *store.Overview) map[string]ConditionCode {
	said := map[string]ConditionCode{}
	say := func(key string, code ConditionCode, problem string) {
		said[key] = code
		cs.add(code, key, time.Time{}).SetText(factReason, health.Text(problem))
	}
	for i := range o.Credentials {
		switch c := &o.Credentials[i]; {
		case c.Problem == "":
		case accounts.Unused(c.Problem):
			say(c.Key, codeConnectionUnused, c.Problem)
		case accounts.Unread(c.Problem):
			say(c.Key, codeConnectionUnread, c.Problem)
		default:
			say(c.Key, codeConnectionUnusable, c.Problem)
		}
	}
	for i := range o.Accounts {
		if a := &o.Accounts[i]; a.Credential != "" && said[a.Credential] == "" && accounts.Unread(a.Problem) {
			say(a.Credential, codeConnectionUnread, a.Problem)
		}
	}
	return said
}

func (cs *conditions) settings(o *store.Overview, stopped map[string][]config.Finding) {
	*cs = append(*cs, o.Settings.Invalid...)
	for name := range o.Settings.Settings.Hosts {
		n := 0
		for i := range o.Settings.Lost {
			if o.Settings.Lost[i].OfHost(name) {
				n++
			}
		}
		for _, f := range config.Check(o.Settings.Settings, nil) {
			if f.StopsHostNamed(name) {
				n++
			}
		}
		if n > 0 {
			cs.add(codeHostStopped, name, time.Time{}).SetNumber(factFaults, float64(n))
		}
	}
	for name, found := range stopped {
		cs.add(codeProfileStopped, name, time.Time{}).SetNumber(factFaults, float64(len(found)))
	}
}

// Stopped is, by profile, why it runs nowhere until its settings are repaired.
func Stopped(o *store.Overview) map[string][]config.Finding {
	out := map[string][]config.Finding{}
	for _, f := range slices.Concat(o.Settings.Lost, config.Check(o.Settings.Settings, nil)) {
		if f.Stops != "" {
			out[f.Stops] = append(out[f.Stops], f)
		}
	}
	return out
}

// profiles adds the kinds of job that a repository uses and no host can start.
func (cs *conditions) profiles(f *Facts, stopped map[string][]config.Finding, excused map[string]bool) {
	for name := range f.Known.Settings.Settings.Profiles {
		used := slices.ContainsFunc(f.Known.Serves, func(r serving.Row) bool { return r.Profile == name && r.Leaving.IsZero() })
		if len(stopped[name]) > 0 || !used {
			continue
		}
		if why := f.unready(name, excused); why != "" {
			cs.add(codeProfileNotReady, name, time.Time{}).SetText(factReason, health.Text(why))
		}
		if runner, ends := f.endingRunner(name, excused); !ends.IsZero() && time.Until(ends) < runnerNotice {
			c := cs.add(codeRunnerOutdated, name, time.Time{})
			c.SetText(factRunner, health.Text(runner))
			c.SetInstant(factNotAfter, ends)
		}
	}
}

// runnerNotice is how long before GitHub sends a runner no more jobs a new image is worth
// a word. GitHub gives a runner 63 days, which begin once a newer one is ready for
// everybody, some weeks after its release: so the word comes two weeks into them
// (https://docs.github.com/en/actions/reference/runners/self-hosted-runners).
const runnerNotice = 49 * 24 * time.Hour

// endingRunner is the runner that ends first in the images of the profile name, on the
// hosts that are not excused, and when GitHub sends it no more jobs.
func (f *Facts) endingRunner(name string, excused map[string]bool) (runner string, ends time.Time) {
	for i := range f.Pool.Hosts {
		h := &f.Pool.Hosts[i]
		if h.Status == nil || excused[h.Host] {
			continue
		}
		for _, p := range h.Status.Profiles {
			if at := f.Pool.Ends[p.Runner]; p.Name == name && !at.IsZero() && (ends.IsZero() || at.Before(ends)) {
				runner, ends = p.Runner, at
			}
		}
	}
	return runner, ends
}

// unready is why no host can start a job of the profile name, empty where one can, or
// where all that could are excused.
func (f *Facts) unready(name string, excused map[string]bool) string {
	hosts := f.hostsOf(name)
	if len(hosts) == 0 {
		return reasonNoHost
	}
	// One that never can run its jobs is none of its machines. Another processor says the
	// least about it, since the settings name machines of all kinds.
	p, never := f.Known.Settings.Settings.Profiles[name], string(hostapi.ReasonOtherArchitecture)
	hosts = slices.DeleteFunc(hosts, func(h *pool.HostView) bool {
		reason := neverOn(h, name, &p)
		if reason != "" && never == string(hostapi.ReasonOtherArchitecture) {
			never = reason
		}
		return reason != ""
	})
	if len(hosts) == 0 {
		return never
	}
	why := ""
	for _, h := range hosts {
		reason := unreadyOn(h, name)
		if reason == "" {
			return ""
		}
		if excused[h.Host] {
			continue
		}
		if why == "" || why == reasonNoHostReady {
			why = reason
		}
	}
	return why
}

// neverOn is why h, as it was seen last, can never run a job of p, the profile name; ""
// where it can, or nobody knows.
func neverOn(h *pool.HostView, name string, p *config.Profile) string {
	st := cmp.Or(h.Seen, h.Status)
	if st == nil {
		return ""
	}
	if !p.Architecture.Fits(st.Architecture) {
		return string(hostapi.ReasonOtherArchitecture)
	}
	for i := range st.Profiles {
		if on := &st.Profiles[i]; on.Name == name && on.Reason.Lasting() {
			return string(on.Reason)
		}
	}
	if c := h.Capacity; c != nil && !unlimited(st) && (int64(p.MilliCPUs) > c.MilliCPUs || int64(p.Memory) > c.Memory || c.Disk > 0 && int64(p.Disk) > c.Disk) {
		return reasonTooLarge
	}
	return ""
}

// hostsOf are the hosts that the profile name names.
func (f *Facts) hostsOf(name string) (out []*pool.HostView) {
	for i := range f.Pool.Hosts {
		if h := &f.Pool.Hosts[i]; slices.Contains(h.Profiles, name) {
			out = append(out, h)
		}
	}
	return out
}

// unreadyOn is why h can start no job of the profile name, empty where it can.
func unreadyOn(h *pool.HostView, name string) string {
	if !h.Serving || h.Status == nil {
		return reasonNoHostReady
	}
	at := slices.IndexFunc(h.Status.Profiles, func(p hostapi.ProfileStatus) bool { return p.Name == name })
	switch {
	case at < 0: // it has the settings with this one not yet
		return reasonNoHostReady
	case h.Status.Profiles[at].Ready:
		return ""
	}
	return cmp.Or(string(h.Status.Profiles[at].Reason), reasonNoHostReady)
}

// places adds the repositories and organizations that get no runner. A key that is gone
// has its own condition.
func (cs *conditions) places(snap *pool.Snapshot) {
	for i := range snap.Scopes {
		sc := &snap.Scopes[i]
		if !sc.Serving && !sc.Pending && !slices.Contains([]string{pool.DetailPoolStopping, pool.DetailNotConnected, pool.DetailUnconfirmed, pool.DetailNameTaken}, sc.Detail) {
			f := cs.add(codePlaceNotServed, placeID(sc.Scope), time.Time{})
			f.SetText(factReason, health.Text(sc.Detail))
			if sc.Detail == pool.DetailHeldByOtherPool && sc.HeldBy != "" {
				f.SetText(factHeldBy, health.Text(sc.HeldBy))
			}
		}
		for _, t := range sc.Taken {
			f := cs.add(codeNameTaken, PlaceOf(sc.Scope)+":"+t.Profile, time.Time{})
			f.SetText(factKind, health.Text(KindOf(&t)))
			f.SetText(factNumber, health.Text(strconv.FormatInt(t.ID, 10)))
		}
	}
	cs.unmatched(snap)
	cs.repositories(snap)
}

func (cs *conditions) repositories(snap *pool.Snapshot) {
	for i := range snap.Repos {
		r := &snap.Repos[i]
		if !r.UnreadSince.IsZero() && snap.At.Sub(r.UnreadSince) > unreadFor {
			f := cs.add(codeQueueUnread, repositoryID(r.Repo), r.UnreadSince)
			if !r.ReadAt.IsZero() {
				f.SetInstant(factReadAt, r.ReadAt)
			}
		}
		switch r.Route.State {
		case pool.RouteNamesNoProfile, pool.RouteForbidden, pool.RouteFailed:
			cs.add(codeRunnerVariableNotSet, repositoryID(r.Repo), time.Time{}).SetText(factState, health.Text(r.Route.State))
		}
	}
}

// unreadFor is how long a queue may go unread before that is a condition.
const unreadFor = 5 * time.Minute

// patience is how long a job may wait for a runner that is not manade's.
const patience = 10 * time.Minute

// unmatched adds the repositories with jobs that no kind takes.
func (cs *conditions) unmatched(snap *pool.Snapshot) {
	n, since := map[string]int{}, map[string]time.Time{}
	for i := range snap.Waiting {
		w := &snap.Waiting[i]
		if w.Reason != pool.JobNoProfile && w.Reason != pool.JobProfileRefuses || snap.At.Sub(w.Created) < patience {
			continue
		}
		n[w.Repo]++
		if at := since[w.Repo]; at.IsZero() || w.Created.Before(at) {
			since[w.Repo] = w.Created
		}
	}
	for repo, count := range n {
		cs.add(codeJobsUnmatched, repositoryID(repo), since[repo]).SetNumber(factWaiting, float64(count))
	}
}

// repositoryID is GitHub's number of the repository with key.
func repositoryID(key string) string { return key[strings.LastIndexByte(key, '/')+1:] }

// placeID is the id of the place with the key scope: repository:<id>, or
// organization:<id>:<profile>, since an organization has a place for each profile.
func placeID(scope string) string {
	if _, profile, org := strings.Cut(strings.TrimPrefix(scope, "org/"), "/"); org && strings.HasPrefix(scope, "org/") {
		return PlaceOf(scope) + ":" + profile
	}
	return PlaceOf(scope)
}

// KindOf is what has the name n at GitHub: scale_set or runner_group.
func KindOf(n *pool.TakenName) string {
	if n.Group {
		return "runner_group"
	}
	return "scale_set"
}

// PlaceOf is where the scope with the key is at GitHub: repository:<id> or
// organization:<id>.
func PlaceOf(scope string) string {
	kind, rest, _ := strings.Cut(scope, "/")
	account, repository, _ := strings.Cut(rest, "/")
	if kind == "repo" {
		return "repository:" + repository
	}
	return "organization:" + account
}
