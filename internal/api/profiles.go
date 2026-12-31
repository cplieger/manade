package api

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"reflect"
	"slices"

	"github.com/cplieger/access"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/status"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

type (
	profileCall     = httpwire.Call[wire.ProfileParams, httpwire.None, httpwire.None, httpwire.None]
	profileAnswer   = httpwire.Status[wire.ProfileView]
	profileListCall = httpwire.Call[httpwire.None, wire.ProfilesQuery, httpwire.None, httpwire.None]
)

func profiles(o *Options) ([]httpwire.Endpoint, []httpwire.Binding) {
	params, view := reflect.TypeFor[wire.ProfileParams](), reflect.TypeFor[wire.ProfileView]()
	const one, commands = "/profiles/{name}", " A kind whose jobs are as good as the machine needs the right commands too: one with all of its rights, its Docker, a folder of it, or a capability that no closed machine gives."
	rows := []httpwire.Endpoint{
		{
			Name: "profiles.list", Method: http.MethodGet, Path: "/profiles", Access: scoped(access.RightView), List: true, Searches: []string{fieldName, "image"}, Changes: []string{listProfiles},
			Summary: "List the kinds of job", Description: "Answers each kind of job by name: its settings, the machines that can start one now, and the repositories that use it.",
			Query: reflect.TypeFor[wire.ProfilesQuery](), Response: reflect.TypeFor[httpwire.List[wire.ProfileView]](),
		},
		{
			Name: "profiles.get", Method: http.MethodGet, Path: one, Access: scoped(access.RightView), Changes: []string{listProfiles},
			Summary: "Read a kind of job", Description: "Answers one kind of job as profiles.list does.",
			Params: params, Response: view, Codes: []errcode.Code{codes.ProfileNotFound},
		},
		{
			Name: "profiles.create", Method: http.MethodPost, Path: "/profiles", Access: scoped(access.RightSettings), Status: http.StatusCreated,
			Summary: "Add a kind of job", Description: "Adds a kind of job by name, with the settings given or the usual ones. A name that is taken is refused, so a call that is sent again adds none." + commands,
			Request: reflect.TypeFor[wire.NewProfile](), Response: view, Codes: saves(codes.ProfileNameInUse, settingsapi.CodeRightMissing),
		},
		{
			Name: "profiles.save", Method: http.MethodPut, Path: one, Access: scoped(access.RightSettings), IfMatch: true,
			Summary: "Save a kind of job", Description: "Saves the settings of a kind of job whole, under the tag they were read with. Jobs that run keep what they were started with." + commands,
			Params: params, Request: reflect.TypeFor[wire.SaveProfile](), Response: view, Codes: saves(codes.ProfileNotFound, settingsapi.CodeRightMissing),
		},
		{
			Name: "profiles.pull", Method: http.MethodPost, Path: one + "/pull", Access: scoped(signin.RightJobs), Status: http.StatusAccepted,
			Summary: "Look for a newer image", Description: "Has every machine that the kind of job runs on look for a newer image of it now. Each does so by itself too, as often as the settings of the pool say. The answer comes at once, and images in profiles.get says when each machine has looked. Jobs that run keep the image that they have.",
			Params: params, Response: view, Codes: []errcode.Code{codes.ProfileNotFound, codes.ProfileNotUp},
		},
		{
			Name: "profiles.delete", Method: http.MethodDelete, Path: one, Access: scoped(access.RightSettings), IfMatch: true, Gone: codes.ProfileNotFound,
			Summary: "Take a kind of job away", Description: "Takes a kind of job out of the settings, and its scale sets away at GitHub. It is refused while a repository uses it or leaves it: give it no repository first, and wait until the last jobs have ended.",
			Params: params, Codes: []errcode.Code{codes.ProfileNotFound, codes.ProfileInUse},
		},
	}
	for i := range rows {
		rows[i].Owners = entryOwners()
	}
	return rows, []httpwire.Binding{
		httpwire.Bind("profiles.list", func(ctx context.Context, c profileListCall) (httpwire.List[wire.ProfileView], error) {
			all, err := profileViews(ctx, o)
			if err != nil {
				return httpwire.List[wire.ProfileView]{}, err
			}
			all = slices.DeleteFunc(all, func(p profile) bool { return !c.Query.Q.Finds(string(p.Name), p.Value.Image) })
			return offered(ctx, c, "profiles.list", all, (*profile).place, c.Query.Offers, (*profile).offer, func(p *profile) wire.ProfileView { return p.ProfileView })
		}),
		httpwire.Bind("profiles.get", func(ctx context.Context, c profileCall) (wire.ProfileView, error) {
			return profileView(ctx, o, c.Params.Name)
		}),
		httpwire.Bind("profiles.create", func(ctx context.Context, c httpwire.Call[httpwire.None, httpwire.None, wire.NewProfile, httpwire.None]) (profileAnswer, error) {
			return addProfile(ctx, o, &c.Body)
		}),
		httpwire.Bind("profiles.save", func(ctx context.Context, c httpwire.Call[wire.ProfileParams, httpwire.None, wire.SaveProfile, httpwire.None]) (wire.ProfileView, error) {
			name := string(c.Params.Name)
			if err := mayRunCommands(ctx, &c.Body.Value); err != nil {
				return wire.ProfileView{}, err
			}
			if err := saveEntry(ctx, o, &store.EntryEdit{Entry: profileEntry(name), Whole: true, Tag: c.IfMatch}, func(set *config.Settings) error {
				set.Profiles[name] = c.Body.Value
				return nil
			}); err != nil {
				return wire.ProfileView{}, err
			}
			return profileView(ctx, o, c.Params.Name)
		}),
		httpwire.Bind("profiles.pull", func(ctx context.Context, c profileCall) (wire.ProfileView, error) {
			if _, err := profileAt(ctx, o, c.Params.Name); err != nil {
				return wire.ProfileView{}, err
			}
			if o.Pool.PullImage(ctx, string(c.Params.Name)) == 0 {
				return wire.ProfileView{}, errProfileNotUp
			}
			return profileView(ctx, o, c.Params.Name)
		}),
		httpwire.Bind("profiles.delete", func(ctx context.Context, c profileCall) (httpwire.None, error) {
			return httpwire.None{}, removeProfile(ctx, o, string(c.Params.Name), c.IfMatch)
		}),
	}
}

func profileEntry(name string) store.Entry { return store.Entry(config.ProfilePath(name)) }

// mayRunCommands refuses a kind of job as good as its machine from somebody who may not
// run commands there.
func mayRunCommands(ctx context.Context, p *config.Profile) error {
	if p.AsMachine() && !may(ctx, access.RightCommands) {
		return &httpwire.Error{Code: settingsapi.CodeRightMissing, Message: `the jobs of this kind are as good as the machine, for which you need the right "` + access.RightCommands + `"`}
	}
	return nil
}

func addProfile(ctx context.Context, o *Options, n *wire.NewProfile) (profileAnswer, error) {
	name, p := string(n.Name), config.NewProfile()
	if !config.IsProfileName(name) {
		return profileAnswer{}, &httpwire.Error{Code: httpwire.CodeInvalidBody, Message: "a kind of job cannot have this name", Fields: []errcode.Field{{Path: fieldName, Code: errcode.FieldPattern}}}
	}
	if n.Value != nil {
		p = *n.Value
	}
	if err := mayRunCommands(ctx, &p); err != nil {
		return profileAnswer{}, err
	}
	if err := saveEntry(ctx, o, &store.EntryEdit{Entry: profileEntry(name), Whole: true}, func(set *config.Settings) error {
		if _, had := set.Profiles[name]; had {
			return &httpwire.Error{Code: codes.ProfileNameInUse, Message: "there is a kind of job of this name"}
		}
		if set.Profiles == nil {
			set.Profiles = map[string]config.Profile{}
		}
		set.Profiles[name] = p
		return nil
	}); err != nil {
		return profileAnswer{}, err
	}
	v, err := profileView(ctx, o, n.Name)
	return profileAnswer{Location: prefix + "/profiles/" + url.PathEscape(name), Body: v}, err
}

func removeProfile(ctx context.Context, o *Options, name, tag string) error {
	err := saveEntry(ctx, o, &store.EntryEdit{Entry: profileEntry(name), Whole: true, Tag: tag}, func(set *config.Settings) error {
		delete(set.Profiles, name)
		return nil
	})
	e, ok := errors.AsType[*httpwire.Error](err)
	if !ok || !slices.ContainsFunc(e.Fields, func(f errcode.Field) bool { return f.Code == codes.ProfileInUse }) {
		return err
	}
	known, fault := o.Store.Overview(ctx)
	if fault != nil {
		return fault
	}
	return inUse(users(&known, name))
}

// inUse refuses to take a kind of job away that the repositories by use.
func inUse(by []string) error {
	return &httpwire.Error{Code: codes.ProfileInUse, Message: "repositories use this kind of job, or their last jobs do", Detail: codes.InUse{By: by}}
}

// profile is a kind of job, with the repositories that keep it from being taken away.
type profile struct {
	by []string
	wire.ProfileView
}

func (p *profile) place() string { return string(p.Name) }

func (p *profile) offer(ctx context.Context) (err error) {
	var used error
	if len(p.by) > 0 {
		used = inUse(p.by)
	}
	p.Offers, err = httpwire.OffersOf(ctx, wire.ProfileOffers{Pull: offerOf(p.pullable()), Delete: offerOf(used)})
	return err
}

var errProfileNotUp = &httpwire.Error{Code: codes.ProfileNotUp, Message: "no machine that this kind of job runs on is connected and answers"}

// pullable is the rule of profiles.pull. The pool asks the same machines.
func (p *profile) pullable() error {
	if len(p.State.Images) == 0 {
		return errProfileNotUp
	}
	return nil
}

// users are the repositories that use the kind of job name, leave it, or have it as
// their usual one: by name, or by their key where no key for GitHub reaches them. An
// account that has it as the usual one for all is "name/*".
func users(o *store.Overview, name string) []string {
	names, by := namesOf(o), []string{}
	add := func(id int64) { by = append(by, cmp.Or(names[id], config.RepositoryKey(id))) }
	for _, r := range o.Serves {
		if r.Profile == name {
			add(r.Repository)
		}
	}
	for _, id := range everyRepository(o) {
		if r, ok := o.Settings.Settings.Repositories[config.RepositoryKey(id)]; ok && r.DefaultProfile == name {
			add(id)
		}
	}
	for key, a := range o.Settings.Settings.Accounts {
		if i := slices.IndexFunc(o.Accounts, func(a store.Account) bool { return config.AccountKey(a.ID) == key }); a.DefaultProfile == name && i >= 0 {
			by = append(by, o.Accounts[i].Name+"/*")
		} else if a.DefaultProfile == name {
			by = append(by, key+"/*")
		}
	}
	slices.Sort(by)
	return slices.Compact(by)
}

// namesOf is what people call each repository that a key reaches, "owner/name".
func namesOf(o *store.Overview) map[int64]string {
	owners, out := map[int64]string{}, map[int64]string{}
	for i := range o.Accounts {
		owners[o.Accounts[i].ID] = o.Accounts[i].Name
	}
	for i := range o.Repositories {
		r := &o.Repositories[i]
		out[r.ID] = owners[r.Account] + "/" + r.Name
	}
	return out
}

func profileView(ctx context.Context, o *Options, name wire.ProfileName) (wire.ProfileView, error) {
	p, err := profileAt(ctx, o, name)
	if err == nil {
		err = p.offer(ctx)
	}
	return p.ProfileView, err
}

func profileAt(ctx context.Context, o *Options, name wire.ProfileName) (*profile, error) {
	all, err := profileViews(ctx, o)
	if err != nil {
		return &profile{}, err
	}
	i := slices.IndexFunc(all, func(p profile) bool { return p.Name == name })
	if i < 0 {
		return &profile{}, missing(profileEntry(string(name)))
	}
	return &all[i], nil
}

// imagesOf is the image of the kind name on each connected machine that it runs on.
func imagesOf(snap *pool.Snapshot, name string) []wire.ProfileImage {
	out := []wire.ProfileImage{}
	for i := range snap.Hosts {
		h := &snap.Hosts[i]
		if h.Status == nil || !h.Checkable {
			continue
		}
		for _, p := range h.Status.Profiles {
			if p.Name == name {
				out = append(out, wire.ProfileImage{
					CheckedAt: p.CheckedAt, FailedAt: p.FailedAt, Failure: p.Failure, Host: h.Host, Image: p.Image, Digest: p.Digest, Runner: p.Runner, Reason: string(p.Reason), Detail: p.Detail, Ready: p.Ready,
				})
			}
		}
	}
	return out
}

func profileViews(ctx context.Context, o *Options) ([]profile, error) {
	known, err := o.Store.Overview(ctx)
	if err != nil {
		return nil, err
	}
	snap, names, set := o.Pool.Snapshot(), namesOf(&known), known.Settings.Settings
	stopped := faults(&known)
	out := make([]profile, 0, len(set.Profiles))
	for _, name := range slices.Sorted(maps.Keys(set.Profiles)) {
		at := profileEntry(name)
		v := wire.ProfileView{
			Name: wire.ProfileName(name), Tag: known.Tags[at], Value: set.Profiles[name], Invalid: unread(&known, at), Running: snap.Revision == known.Settings.Revision,
			State: wire.ProfileState{ReadyOn: readyOn(&snap, name), Images: imagesOf(&snap, name), PullAskedAt: snap.Pulls[name], Serves: []wire.RepositoryName{}, Leaving: []wire.RepositoryName{}, Stopped: stopped[name]},
		}
		for _, r := range known.Serves {
			ref := wire.RepositoryName{ID: wire.GitHubID(r.Repository), Name: names[r.Repository]}
			switch {
			case r.Profile != name:
			case r.Leaving.IsZero():
				v.State.Serves = append(v.State.Serves, ref)
			default:
				v.State.Leaving = append(v.State.Leaving, ref)
			}
		}
		out = append(out, profile{ProfileView: v, by: users(&known, name)})
	}
	return saw(o, listProfiles, out), nil
}

// faults is, by kind of job, why it runs nowhere until its settings are repaired.
func faults(o *store.Overview) map[string][]wire.ProfileFault {
	out := map[string][]wire.ProfileFault{}
	for name, found := range status.Stopped(o) {
		for _, f := range found {
			out[name] = append(out[name], wire.ProfileFault{Path: f.Path, Code: string(f.Code)})
		}
	}
	return out
}

// readyOn are the machines that take jobs and have what one of the kind name needs.
func readyOn(snap *pool.Snapshot, name string) []string {
	out := []string{}
	for i := range snap.Hosts {
		h := &snap.Hosts[i]
		if h.Serving && h.Status != nil && slices.ContainsFunc(h.Status.Profiles, func(p hostapi.ProfileStatus) bool { return p.Name == name && p.Ready }) {
			out = append(out, h.Host)
		}
	}
	return out
}
