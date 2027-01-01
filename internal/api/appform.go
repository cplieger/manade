package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/forgeapi/forgewire"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/apps"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire"
	"github.com/cplieger/manade/internal/accounts"
	"github.com/cplieger/manade/internal/appform"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/github"
	"github.com/cplieger/manade/internal/wire"
)

// homepage is what GitHub shows with an App that manade has made.
const homepage = "https://github.com/cplieger/manade"

// appWait bounds turning a code in and keeping the key. Whoever asked may have gone, but a
// code counts once, and its key is nowhere else. A proxy such as nginx gives up on an answer
// after a minute.
const appWait = 45 * time.Second

// appForms are the calls that make a GitHub App through GitHub's own form, so that nobody
// ever sees or copies its key.
func appForms(o *Options) ([]httpwire.Endpoint, []httpwire.Binding) {
	forms, owners := &appform.Forms{}, []*httpwire.Owner{storewire.Owner()}
	return []httpwire.Endpoint{
		{
			Name: "connections.start_app", Method: http.MethodPost, Path: "/connections/start-app", Access: scoped(access.RightConnections), Owners: owners,
			Summary: "Begin to make a GitHub App", Description: "Answers the form that makes a private GitHub App with the rights that manade needs, for a browser to send to GitHub. A person presses a button there, and GitHub sends the browser to return_to with a code and the state behind it, for connections.finish_app. One App serves one owner, so make one for each. The form counts for an hour, for who asked for it, and until manade starts again. Whoever sees the code can fetch the key of the App until somebody has turned the code in.",
			Request: reflect.TypeFor[wire.NewApp](), Response: reflect.TypeFor[wire.AppForm](), Codes: []errcode.Code{httpwire.CodeInvalidBody, codes.KeyFileMissing},
		},
		{
			Name: "connections.finish_app", Method: http.MethodPost, Path: "/connections/finish-app", Access: scoped(access.RightConnections), Owners: owners, Status: http.StatusCreated,
			Summary: "Take over a new GitHub App", Description: "Turns the code that GitHub has given into the App and its key, and keeps the key as forge.connect does. Its owner then says at install_url which repositories the App may reach. After a lost answer the key is there under the App's name, or the form has ended: see connections.list.",
			Request: reflect.TypeFor[wire.FinishApp](), Response: reflect.TypeFor[wire.AppMade](), Codes: []errcode.Code{codes.AppFormEnded, codes.AppCodeRefused, codes.AppNotFetched, codes.AppKeyLost},
		},
	}, []httpwire.Binding{
		bind(o, "connections.start_app", func(ctx context.Context, c httpwire.Call[httpwire.None, httpwire.None, wire.NewApp, httpwire.None]) (wire.AppForm, error) {
			if err := sealable(o); err != nil {
				return wire.AppForm{}, err
			}
			return startApp(ctx, forms, &c.Body)
		}),
		bind(o, "connections.finish_app", func(ctx context.Context, c httpwire.Call[httpwire.None, httpwire.None, wire.FinishApp, httpwire.None]) (httpwire.Status[wire.AppMade], error) {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), appWait)
			defer cancel()
			made, at, err := finishApp(ctx, o, forms, &c.Body)
			return httpwire.Status[wire.AppMade]{Body: made, Location: at}, err
		}),
	}
}

func startApp(ctx context.Context, forms *appform.Forms, b *wire.NewApp) (wire.AppForm, error) {
	who, err := caller(ctx)
	if err != nil {
		return wire.AppForm{}, err
	}
	to, err := url.Parse(b.ReturnTo)
	if err != nil || to.Scheme != "https" || to.Hostname() == "" || to.User != nil || to.RawQuery != "" || to.Fragment != "" || !calledAt(ctx, to.Hostname()) {
		return wire.AppForm{}, &httpwire.Error{Code: httpwire.CodeInvalidBody, Message: "GitHub sends the browser to a page over HTTPS at the address that manade was called at", Fields: errcode.FieldErrors{{Path: "return_to", Code: errcode.FieldPattern}}}
	}
	if b.RunnerGroups && b.Organization == "" {
		return wire.AppForm{}, &httpwire.Error{Code: httpwire.CodeInvalidBody, Message: "only an organization has runner groups", Fields: errcode.FieldErrors{{Path: "organization", Code: errcode.FieldRequired}}}
	}
	name := string(b.Name)
	if name == "" { // no two Apps at GitHub have the same
		raw := make([]byte, 3)
		_, _ = rand.Read(raw) // never fails
		name = "manade-" + hex.EncodeToString(raw)
	}
	f, err := forms.Start(&appform.Asked{
		Who: who.Principal + " " + who.Session, Organization: string(b.Organization), Name: name, Homepage: homepage, ReturnTo: b.ReturnTo,
		Rights: github.Rights(b.Organization != "", b.RunnerGroups),
	}, time.Now())
	if err != nil {
		return wire.AppForm{}, err
	}
	return wire.AppForm{EndsAt: f.EndsAt, URL: f.URL, Manifest: f.Manifest, State: f.State}, nil
}

// calledAt reports whether the call came to host: the code goes to no other computer.
func calledAt(ctx context.Context, host string) bool {
	at, ok := httpserver.MatchedAuthority(ctx)
	if name, _, err := net.SplitHostPort(at); err == nil {
		at = name
	}
	return ok && strings.EqualFold(strings.Trim(at, "[]"), host)
}

func finishApp(ctx context.Context, o *Options, forms *appform.Forms, b *wire.FinishApp) (made wire.AppMade, location string, err error) {
	who, err := caller(ctx)
	if err != nil {
		return made, "", err
	}
	form, ok := forms.Take(who.Principal+" "+who.Session, string(b.State), time.Now())
	if !ok {
		return made, "", &httpwire.Error{Code: codes.AppFormEnded, Message: "no form of yours with this state is open"}
	}
	app, err := o.GitHub.FetchApp(ctx, masked.NewSecret(string(b.Code)))
	if err != nil {
		return made, "", notFetched(ctx, o, err, &form)
	}
	key, err := keepApp(ctx, o, who, &app)
	if err != nil {
		return made, "", keyLost(ctx, o, err, pageOf(ownerOf(&app.App))+"/"+url.PathEscape(app.App.Slug))
	}
	v, err := viewOf(ctx, o, wire.ConnectionKey(key))
	return wire.AppMade{Connection: v, InstallURL: cmp.Or(app.App.InstallURL, "https://github.com/apps/"+url.PathEscape(app.App.Slug)+"/installations/new")}, prefix + "/connections/" + key, err
}

func pageOf(organization string) string { return "https://github.com" + appform.Page(organization) }

// ownerOf is the organization that owns a, "" for a person.
func ownerOf(a *apps.App) string {
	if a.Owner.Kind == forgeapi.OwnerOrg {
		return a.Owner.Login
	}
	return ""
}

// notFetched is what somebody hears whose code gave no key. The form is open again where
// the code was not turned in, or can have been cut short on its way here.
func notFetched(ctx context.Context, o *Options, err error, form *appform.Taken) error {
	fe, ok := errors.AsType[*forgeapi.Error](err)
	switch {
	case ok && (fe.Code == forgeapi.CodeOutcomeUnknown || fe.Code == forgeapi.CodeAnswerMismatch || fe.Code == forgeapi.CodeAppKeyInvalid):
		return keyLost(ctx, o, err, pageOf(form.Organization))
	case ok && fe.Code == forgeapi.CodeGone:
		form.Back()
		return &httpwire.Error{Code: codes.AppCodeRefused, Message: "GitHub does not take this code"}
	}
	form.Back()
	return &httpwire.Error{Code: codes.AppNotFetched, Message: "GitHub did not answer with the App", Detail: codes.NotReached{Problem: accounts.ProblemOf(err)}}
}

// keyLost is what somebody hears whose App stands at GitHub, perhaps, and has no key here.
func keyLost(ctx context.Context, o *Options, err error, page string) error {
	cmp.Or(o.Log, slog.Default()).ErrorContext(ctx, "connection.app_key.lost", "detail", "somebody has to make another key on the App's page", "page", page, "error", err)
	at := codes.AppAt{Page: page}
	if _, atGitHub := errors.AsType[*forgeapi.Error](err); atGitHub {
		at.Problem = accounts.ProblemOf(err)
	}
	return &httpwire.Error{Code: codes.AppKeyLost, Message: "the key of the App is perhaps not kept", Detail: at}
}

// keepWaits are the times between the tries to keep a key, which nobody can fetch again.
var keepWaits = []time.Duration{time.Second, 5 * time.Second, 15 * time.Second}

// keepApp checks the App's key and saves it as one that somebody gives by hand, under a
// name of its own.
func keepApp(ctx context.Context, o *Options, who forgewire.Caller, m *apps.Manifest) (key string, err error) {
	var saved int64 // the binding that the last try sent to the store
	for _, wait := range append(slices.Clone(keepWaits), 0) {
		if saved != 0 { // it can have been saved although the try did not end well
			if c, there, e := o.Store.Credential(ctx, key); e == nil && there && c.Binding == saved {
				err = nil
			}
		}
		if key == "" || err != nil {
			key, err = keepOnce(ctx, o, who, m, &saved)
		}
		if err == nil {
			o.GitHub.ReadAgain(key)
			return key, nil
		}
		select {
		case <-ctx.Done():
			return key, err
		case <-time.After(wait):
		}
	}
	return key, err
}

// keepOnce is one try, which writes over no other key.
func keepOnce(ctx context.Context, o *Options, who forgewire.Caller, m *apps.Manifest, saved *int64) (key string, err error) {
	id := strconv.FormatInt(m.App.ID, 10)
	if key, err = freeKey(ctx, o, m.App.Slug, "app-"+id); err != nil {
		return key, err
	}
	d := &forgewire.Draft{
		Key: key, Connection: o.GitHub.Connection(),
		Credential: forgewire.Credential{App: &forgewire.AppKey{Issuer: id, PEM: m.Key}},
	}
	checked, err := o.GitHub.Connector().Check(ctx, who, d)
	if err != nil {
		return key, err
	}
	_, err = o.GitHub.Connector().Save(ctx, who, d, checked.Ticket, func(ctx context.Context, s *forgewire.Saving) error {
		if s.Expected != 0 || s.Stored == nil {
			return fmt.Errorf("%w: another key has the name %s now", forgewire.ErrNothingSaved, key)
		}
		*saved = s.Stored.Binding
		return o.GitHub.SaveConnection(ctx, actor(ctx), s, m.App.Name)
	})
	return key, err
}

// freeKey is slug where no key has that name, or the first of other, other-2 and so on
// that is free.
func freeKey(ctx context.Context, o *Options, slug, other string) (string, error) {
	for n, key := 1, slug; ; n++ {
		_, taken, err := o.Store.Credential(ctx, key)
		if err != nil || !taken && health.ValidID(key) {
			return key, err
		}
		if key = other; n > 1 {
			key += "-" + strconv.Itoa(n)
		}
	}
}
