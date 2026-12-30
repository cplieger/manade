package api

import (
	"cmp"
	"context"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"reflect"
	"slices"
	"strconv"

	"github.com/cplieger/access"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/enrol"
	"github.com/cplieger/manade/internal/hostlink"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

// Joining is how machines on other computers join.
type Joining interface {
	CreateToken(ctx context.Context, q *enrol.TokenRequest) (enrol.JoinToken, error)
}

type (
	hostCall     = httpwire.Call[wire.HostParams, httpwire.None, httpwire.None, httpwire.None]
	hostAnswer   = httpwire.Status[wire.HostAdded]
	hostListCall = httpwire.Call[httpwire.None, wire.HostsQuery, httpwire.None, httpwire.None]
)

func hosts(o *Options) ([]httpwire.Endpoint, []httpwire.Binding) {
	params, view, code := reflect.TypeFor[wire.HostParams](), reflect.TypeFor[wire.HostView](), reflect.TypeFor[wire.JoinCode]()
	unknown := []errcode.Code{codes.HostNotFound}
	const one = "/hosts/{name}"
	rows := []httpwire.Endpoint{
		{
			Name: "hosts.list", Method: http.MethodGet, Path: "/hosts", Access: scoped(access.RightView), List: true, Changes: []string{listHosts},
			Summary: "List the machines", Description: "Answers each machine by name: its settings, whether it takes jobs and why not, and what its jobs have of it.",
			Query: reflect.TypeFor[wire.HostsQuery](), Response: reflect.TypeFor[httpwire.List[wire.HostView]](),
		},
		{
			Name: "hosts.get", Method: http.MethodGet, Path: one, Access: scoped(access.RightView), Changes: []string{listHosts},
			Summary: "Read a machine", Description: "Answers one machine as hosts.list does.",
			Params: params, Response: view, Codes: unknown,
		},
		{
			Name: "hosts.create", Method: http.MethodPost, Path: "/hosts", Access: scoped(signin.RightMachines), Status: http.StatusCreated, ShownOnce: true,
			Summary: "Add a machine", Description: "Adds a machine by name, with the settings given or the usual ones. With join it answers a join code too, which another computer joins with once, within a day; the code is shown in this answer alone. After a lost answer the machine is there, and hosts.join gives a new code. A name that is taken is refused: a machine that is replaced keeps its entry and gets a new code by hosts.join.",
			Request: reflect.TypeFor[wire.NewHost](), Response: reflect.TypeFor[wire.HostAdded](), Codes: saves(codes.HostAddressUnusable, codes.HostListenerDown, codes.HostNameInUse),
		},
		{
			Name: "hosts.save", Method: http.MethodPut, Path: one, Access: scoped(signin.RightMachines), IfMatch: true,
			Summary: "Save a machine's settings", Description: "Saves the settings of a machine whole, under the tag they were read with. What the lines in its own start file do not allow is refused, once it has said what they are (limits in hosts.get). A machine keeps running its jobs, and takes a change of its network once those that need the old one have ended.",
			Params: params, Request: reflect.TypeFor[wire.SaveHost](), Response: view, Codes: saves(codes.HostNotFound),
		},
		{
			Name: "hosts.delete", Method: http.MethodDelete, Path: one, Access: scoped(signin.RightMachines), IfMatch: true, Gone: codes.HostNotFound,
			Summary: "Take a machine away", Description: "Takes a machine out of the settings, with its key and its join code, so it cannot come back without a new code. It gets no new job. Those that run there end by themselves, and the machine is let go after the last one. It is refused while a kind of job names the machine.",
			Params: params, Codes: []errcode.Code{codes.HostNotFound, codes.HostInUse},
		},
		{
			Name: "hosts.join", Method: http.MethodPost, Path: one + "/join", Access: scoped(signin.RightMachines), ShownOnce: true,
			Summary: "Make a join code for a machine", Description: "Answers a code that another computer joins with once, within a day, under this name. It ends an earlier code that nobody has used. A machine that has the name now keeps it until the new one comes, and is then let go. One on the control plane's own computer cannot connect anew while a code is open for its name, so end a code that you do not need with hosts.cancel_join.",
			Params: params, Response: code, Codes: []errcode.Code{codes.HostNotFound, codes.HostAddressUnusable, codes.HostListenerDown},
		},
		{
			Name: "hosts.cancel_join", Method: http.MethodPost, Path: one + "/cancel-join", Access: scoped(signin.RightMachines),
			Summary: "End a machine's join code", Description: "Ends the join code of a machine that nobody has used. A machine that has joined stays. A repeat changes nothing.",
			Params: params, Response: view, Codes: unknown,
		},
		{
			Name: "hosts.check", Method: http.MethodPost, Path: one + "/check", Access: scoped(signin.RightJobs), Status: http.StatusAccepted,
			Summary: "Check what a machine's jobs can reach", Description: "Has a machine check now that its jobs reach nothing of your network. It does so by itself every ten minutes, and after each change. The answer comes at once, and check_ended_at in hosts.get says when it has ended. A machine that takes jobs goes on taking them meanwhile. A repeat asks once more.",
			Params: params, Response: view, Codes: []errcode.Code{codes.HostNotFound, codes.HostNotUp},
		},
		{
			Name: "hosts.apply_now", Method: http.MethodPost, Path: one + "/apply-now", Access: scoped(signin.RightJobs), Status: http.StatusAccepted,
			Summary: "Apply a machine's settings now", Description: "Ends the jobs that a change of a machine's network waits for, so that it takes place at once. GitHub calls them failed. The answer comes at once, and waited_for in hosts.get says how many are left. Without such jobs it changes nothing.",
			Params: params, Response: view, Codes: []errcode.Code{codes.HostNotFound, codes.PoolBehind},
		},
		{
			Name: "hosts.pause", Method: http.MethodPost, Path: one + "/pause", Access: scoped(signin.RightJobs),
			Summary: "Pause a machine", Description: "Has a machine take no new job. Those that run there go on. A repeat changes nothing.",
			Params: params, Response: view, Codes: unknown,
		},
		{
			Name: "hosts.resume", Method: http.MethodPost, Path: one + "/resume", Access: scoped(signin.RightJobs),
			Summary: "Have a machine take jobs again", Description: "Ends a pause. A repeat changes nothing.",
			Params: params, Response: view, Codes: unknown,
		},
	}
	for i := range rows {
		rows[i].Owners = entryOwners()
	}
	return rows, []httpwire.Binding{
		httpwire.Bind("hosts.list", func(ctx context.Context, c hostListCall) (httpwire.List[wire.HostView], error) {
			all, err := hostViews(ctx, o)
			if err != nil {
				return httpwire.List[wire.HostView]{}, err
			}
			return offered(ctx, c, "hosts.list", all, (*host).place, c.Query.Offers, (*host).offer, func(h *host) wire.HostView { return h.HostView })
		}),
		httpwire.Bind("hosts.get", func(ctx context.Context, c hostCall) (wire.HostView, error) { return hostView(ctx, o, c.Params.Name) }),
		httpwire.Bind("hosts.create", func(ctx context.Context, c httpwire.Call[httpwire.None, httpwire.None, wire.NewHost, httpwire.None]) (hostAnswer, error) {
			return addHost(ctx, o, &c.Body)
		}),
		httpwire.Bind("hosts.save", func(ctx context.Context, c httpwire.Call[wire.HostParams, httpwire.None, wire.SaveHost, httpwire.None]) (wire.HostView, error) {
			name := string(c.Params.Name)
			if err := saveEntry(ctx, o, &store.EntryEdit{Entry: hostEntry(name), Whole: true, Tag: c.IfMatch}, func(set *config.Settings) error {
				h := set.Hosts[name]
				h.Room, h.Network = c.Body.Value.Room, c.Body.Value.Network
				set.Hosts[name] = h
				return nil
			}); err != nil {
				return wire.HostView{}, err
			}
			return hostView(ctx, o, c.Params.Name)
		}),
		httpwire.Bind("hosts.delete", func(ctx context.Context, c hostCall) (httpwire.None, error) {
			return httpwire.None{}, removeHost(ctx, o, string(c.Params.Name), c.IfMatch)
		}),
		httpwire.Bind("hosts.join", func(ctx context.Context, c hostCall) (wire.JoinCode, error) {
			return joinAgain(ctx, o, string(c.Params.Name))
		}),
		httpwire.Bind("hosts.cancel_join", func(ctx context.Context, c hostCall) (wire.HostView, error) {
			if err := o.Store.UpdateEnrol(ctx, func(tx *store.EnrolTx) error { return tx.CancelJoins(actor(ctx), string(c.Params.Name)) }); err != nil {
				return wire.HostView{}, err
			}
			return hostView(ctx, o, c.Params.Name)
		}),
		httpwire.Bind("hosts.check", checkHost(o)),
		httpwire.Bind("hosts.apply_now", applyNow(o)),
		httpwire.Bind("hosts.pause", accepting(o, false)),
		httpwire.Bind("hosts.resume", accepting(o, true)),
	}
}

type hostHandler = httpwire.Handler[wire.HostParams, httpwire.None, httpwire.None, httpwire.None, wire.HostView]

func checkHost(o *Options) hostHandler {
	return func(ctx context.Context, c hostCall) (wire.HostView, error) {
		h, err := hostAt(ctx, o, c.Params.Name)
		if err != nil {
			return wire.HostView{}, err
		}
		if err := h.checkable(); err != nil {
			return wire.HostView{}, err
		}
		if !o.Pool.Check(string(c.Params.Name)) {
			return wire.HostView{}, errNotUp
		}
		return hostView(ctx, o, c.Params.Name)
	}
}

func applyNow(o *Options) hostHandler {
	return func(ctx context.Context, c hostCall) (wire.HostView, error) {
		if _, err := hostAt(ctx, o, c.Params.Name); err != nil {
			return wire.HostView{}, err
		}
		name := string(c.Params.Name)
		if err := stopAll(ctx, o, hostEntry(name), func() int { return o.Pool.StopWaitedFor(name) }); err != nil {
			return wire.HostView{}, err
		}
		return hostView(ctx, o, c.Params.Name)
	}
}

func hostEntry(name string) store.Entry { return store.Entry(config.HostPath(name)) }

func accepting(o *Options, on bool) hostHandler {
	return func(ctx context.Context, c hostCall) (wire.HostView, error) {
		name := string(c.Params.Name)
		if h, err := hostView(ctx, o, c.Params.Name); err != nil || h.Accepting == on {
			return h, err
		}
		if err := saveEntry(ctx, o, &store.EntryEdit{Entry: hostEntry(name)}, func(set *config.Settings) error {
			h, ok := set.Hosts[name]
			if !ok {
				return store.ErrNoEntry
			}
			h.Accepting = on
			set.Hosts[name] = h
			return nil
		}); err != nil {
			return wire.HostView{}, err
		}
		return hostView(ctx, o, c.Params.Name)
	}
}

func addHost(ctx context.Context, o *Options, n *wire.NewHost) (hostAnswer, error) {
	var out hostAnswer
	name := string(n.Name)
	if !config.IsHostName(name) || name == hostlink.ControlPlaneName {
		return out, &httpwire.Error{Code: httpwire.CodeInvalidBody, Message: "a machine cannot have this name", Fields: []errcode.Field{{Path: "name", Code: errcode.FieldPattern}}}
	}
	save := func(ctx context.Context, with func(*store.EnrolTx) error) error {
		return putEntry(ctx, o, &store.EntryEdit{Entry: hostEntry(name), Whole: true, With: with}, func(set *config.Settings) error { return putHost(set, name, n.Value) })
	}
	var err error
	if !n.Join {
		err = save(ctx, nil)
	} else {
		out.Body.Join = new(wire.JoinCode)
		*out.Body.Join, err = joinCode(ctx, o, name, save)
	}
	if err != nil {
		return hostAnswer{}, err
	}
	// Only now: the pool lets a machine of before go, which waits for the name while a
	// code is made for it.
	o.Pool.Running(ctx)
	out.Location = prefix + "/hosts/" + url.PathEscape(name)
	out.Body.Host, err = hostView(ctx, o, n.Name)
	return out, err
}

var errHostThere = &httpwire.Error{Code: codes.HostNameInUse, Message: "there is a machine of this name"}

// putHost adds the host name to set, with the usual settings where v is nil.
func putHost(set *config.Settings, name string, v *wire.HostSettings) error {
	if _, had := set.Hosts[name]; had {
		return errHostThere
	}
	h := config.NewHost()
	if v != nil {
		h.Room, h.Network = v.Room, v.Network
	}
	if set.Hosts == nil {
		set.Hosts = map[string]config.Host{}
	}
	set.Hosts[name] = h
	return nil
}

// joinCode makes a join code for the machine name, saved by save.
func joinCode(ctx context.Context, o *Options, name string, save func(context.Context, func(*store.EnrolTx) error) error) (wire.JoinCode, error) {
	now, err := o.Store.Settings(ctx)
	if err != nil {
		return wire.JoinCode{}, err
	}
	t, err := o.Joining.CreateToken(ctx, &enrol.TokenRequest{By: *actor(ctx), Name: name, Address: now.Settings.Installation.HostAddress, Save: save})
	return wire.JoinCode{EndsAt: t.ExpiresAt, Code: t.Token}, err
}

// joinAgain makes a join code for a machine that the settings have.
func joinAgain(ctx context.Context, o *Options, name string) (wire.JoinCode, error) {
	return joinCode(ctx, o, name, func(ctx context.Context, with func(*store.EnrolTx) error) error {
		return o.Store.UpdateEnrol(ctx, func(tx *store.EnrolTx) error {
			if has, err := tx.HasHost(name); err != nil || !has {
				return cmp.Or(err, missing(hostEntry(name)))
			}
			return with(tx)
		})
	})
}

func removeHost(ctx context.Context, o *Options, name, tag string) error {
	return saveEntry(ctx, o, &store.EntryEdit{Entry: hostEntry(name), Tag: tag}, func(set *config.Settings) error {
		if err := removable(set, name); err != nil {
			return err
		}
		delete(set.Hosts, name)
		return nil
	})
}

// removable is the rule of hosts.delete.
func removable(set *config.Settings, name string) error {
	var by []string
	for kind, p := range set.Profiles {
		if slices.Contains(p.Hosts, name) {
			by = append(by, kind)
		}
	}
	if len(by) == 0 {
		return nil
	}
	slices.Sort(by)
	return &httpwire.Error{Code: codes.HostInUse, Message: "kinds of job name this machine", Detail: codes.InUse{By: by}}
}

// host is a machine, with what the rules of its calls ask.
type host struct {
	wire.HostView
	set *config.Settings
	// toEnd is how many jobs hosts.apply_now would end.
	toEnd int
	up    bool
}

func (h *host) place() string { return string(h.Name) }

func (h *host) offer(ctx context.Context) (err error) {
	h.Offers, err = httpwire.OffersOf(ctx, wire.HostOffers{
		Pause: offerOf(offeredIf(h.Accepting)), Resume: offerOf(offeredIf(!h.Accepting)), Check: offerOf(h.checkable()),
		ApplyNow: offerOf(offeredIf(h.toEnd > 0)), CancelJoin: offerOf(offeredIf(!h.State.JoinEndsAt.IsZero())),
		Delete: offerOf(removable(h.set, string(h.Name))),
	})
	return err
}

// offeredIf is the rule of a call that changes nothing where is does not hold.
func offeredIf(is bool) error {
	if !is {
		return httpwire.ErrNotOffered
	}
	return nil
}

// offerOf is an offer that holds nothing, by the answer of its rule.
func offerOf(rule error) httpwire.Offer[httpwire.None] {
	return httpwire.OfferOf(httpwire.None{}, rule)
}

var errNotUp = &httpwire.Error{Code: codes.HostNotUp, Message: "the machine is not connected, or is still starting"}

// checkable is the rule of hosts.check.
func (h *host) checkable() error {
	if !h.up {
		return errNotUp
	}
	return nil
}

// stopAll has stop end jobs over the entry at of the settings, by those that are saved
// now, and journals how many there were.
func stopAll(ctx context.Context, o *Options, at store.Entry, stop func() int) error {
	if !o.Pool.Running(ctx) {
		return &httpwire.Error{Code: codes.PoolBehind, Message: "manade does not work by the newest settings yet, by which these jobs may go on"}
	}
	n := stop()
	if n == 0 {
		return nil
	}
	return o.Store.Note(ctx, actor(ctx), store.ActJobsStopped, string(at), map[string]string{"jobs": strconv.Itoa(n)})
}

func hostView(ctx context.Context, o *Options, name wire.HostName) (wire.HostView, error) {
	h, err := hostAt(ctx, o, name)
	if err == nil {
		err = h.offer(ctx)
	}
	return h.HostView, err
}

func hostAt(ctx context.Context, o *Options, name wire.HostName) (*host, error) {
	all, err := hostViews(ctx, o)
	if err != nil {
		return &host{}, err
	}
	i := slices.IndexFunc(all, func(h host) bool { return h.Name == name })
	if i < 0 {
		return &host{}, missing(hostEntry(string(name)))
	}
	return &all[i], nil
}

func hostViews(ctx context.Context, o *Options) ([]host, error) {
	known, err := o.Store.Overview(ctx)
	if err != nil {
		return nil, err
	}
	snap := o.Pool.Snapshot()
	out := make([]host, 0, len(known.Settings.Settings.Hosts))
	for _, name := range slices.Sorted(maps.Keys(known.Settings.Settings.Hosts)) {
		h, at := known.Settings.Settings.Hosts[name], hostEntry(name)
		v := host{
			set:  known.Settings.Settings,
			Name: wire.HostName(name), Tag: known.Tags[at], Value: wire.HostSettings{Room: h.Room, Network: h.Network}, Invalid: unread(&known, at),
			Accepting: h.Accepting, Running: snap.Revision == known.Settings.Revision,
			State: wire.HostState{Is: "disconnected", Profiles: []string{}, JoinedAt: known.Pins[name].EnrolledAt, JoinEndsAt: known.Joins[name]},
		}
		if c := known.Limits[name]; c != nil {
			v.Limits = &wire.HostLimits{Private: append([]netip.Prefix{}, c.Private...), Blocked: append([]netip.Prefix{}, c.Block...), Internet: !c.NoInternet, IPv6: c.IPv6, Open: c.Open && !c.NoInternet}
		}
		if i := slices.IndexFunc(snap.Hosts, func(h pool.HostView) bool { return h.Host == name }); i >= 0 {
			stateOf(&v.State, &snap.Hosts[i])
			v.toEnd, v.up = snap.Hosts[i].ToEnd, snap.Hosts[i].Checkable
		}
		out = append(out, v)
	}
	return saw(o, listHosts, out), nil
}

func resources(r *pool.Resources) wire.Resources {
	return wire.Resources{MilliCPUs: config.Amount(r.MilliCPUs), Memory: config.Amount(r.Memory), Disk: config.Amount(r.Disk)}
}

// stateOf fills s with how the pool sees h.
func stateOf(s *wire.HostState, h *pool.HostView) {
	s.Is, s.Detail, s.Connected = wire.HostCondition(h.State), h.Detail, h.Connected
	s.ProvedAt, s.CheckingUntil, s.CheckAskedAt, s.CheckEndedAt = h.ProvedAt, h.ProbeUntil, h.CheckAsked, h.CheckEnded
	s.Since, s.WaitedFor = h.StateSince, count(h.WaitedFor)
	s.Reserved = resources(&h.Reserved)
	if h.Capacity != nil {
		s.Capacity = new(resources(h.Capacity))
	}
	s.Profiles = append(s.Profiles, h.Profiles...)
	for _, r := range h.Runners {
		s.Jobs += int32(r.Busy)                 //nolint:gosec // G115: at most config's 10,000 on a machine
		s.Waiting += int32(r.Starting + r.Idle) //nolint:gosec // G115: as above
	}
	if h.ProbeFailed && h.Probe != nil {
		for _, c := range h.Probe.Checks {
			if c.Required && !c.Pass {
				s.NotPassed = append(s.NotPassed, wire.HostCheck{Name: c.Name, Target: c.Target, Leg: c.Leg, Reason: c.Reason})
			}
		}
	}
	if h.Seen == nil {
		return
	}
	s.Version, s.Architecture = h.Seen.Version, h.Seen.Architecture
	if r := h.Seen.Section.Refused; r != nil {
		for _, e := range r.Errors {
			s.Refused = append(s.Refused, wire.HostRefusal{Path: e.Path, Reason: e.Message})
		}
	}
}
