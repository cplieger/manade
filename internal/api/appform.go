package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"time"

	"github.com/cplieger/access"
	"github.com/cplieger/forgeapi/forgewire"
	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/github/apps"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/health/v2"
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
// code counts once, and its key is nowhere else.
const appWait = time.Minute

// appForms are the calls that make a GitHub App through GitHub's own form, so that nobody
// ever sees or copies its key.
func appForms(o *Options) ([]httpwire.Endpoint, []httpwire.Binding) {
	forms, owners := &appform.Forms{}, []*httpwire.Owner{storewire.Owner()}
	return []httpwire.Endpoint{
		{
			Name: "connections.start_app", Method: http.MethodPost, Path: "/connections/start-app", Access: scoped(access.RightConnections), Owners: owners,
			Summary: "Begin to make a GitHub App", Description: "Answers the form that makes a private GitHub App with the rights that manade needs, for a browser to send to GitHub. A person presses a button there, and GitHub sends the browser to return_to with a code and the state behind it, for connections.finish_app. One App serves one owner, so make one for each. The form counts for an hour, for who asked for it, and until manade starts again.",
			Request: reflect.TypeFor[wire.NewApp](), Response: reflect.TypeFor[wire.AppForm](), Codes: []errcode.Code{httpwire.CodeInvalidBody},
		},
		{
			Name: "connections.finish_app", Method: http.MethodPost, Path: "/connections/finish-app", Access: scoped(access.RightConnections), Owners: owners, Status: http.StatusCreated,
			Summary: "Take over a new GitHub App", Description: "Turns the code that GitHub has given into the App and its key, and keeps the key as forge.connect does. Its owner then says at install_url which repositories the App may reach. After a lost answer the key is there under the App's name, or the form has ended: see connections.list.",
			Request: reflect.TypeFor[wire.FinishApp](), Response: reflect.TypeFor[wire.AppMade](), Codes: []errcode.Code{codes.AppFormEnded, codes.AppNotFetched, codes.AppKeyLost},
		},
	}, []httpwire.Binding{
		httpwire.Bind("connections.start_app", func(ctx context.Context, c httpwire.Call[httpwire.None, httpwire.None, wire.NewApp, httpwire.None]) (wire.AppForm, error) {
			return startApp(ctx, forms, &c.Body)
		}),
		httpwire.Bind("connections.finish_app", func(ctx context.Context, c httpwire.Call[httpwire.None, httpwire.None, wire.FinishApp, httpwire.None]) (httpwire.Status[wire.AppMade], error) {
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
	if err != nil || to.Scheme != "https" || to.Hostname() == "" || to.User != nil || to.RawQuery != "" || to.Fragment != "" {
		return wire.AppForm{}, &httpwire.Error{Code: httpwire.CodeInvalidBody, Message: "GitHub can send nobody there", Fields: errcode.FieldErrors{{Path: "return_to", Code: errcode.FieldPattern}}}
	}
	name := string(b.Name)
	if name == "" { // no two Apps at GitHub have the same
		raw := make([]byte, 3)
		_, _ = rand.Read(raw) // never fails
		name = "manade-" + hex.EncodeToString(raw)
	}
	f, err := forms.Start(&appform.Asked{
		Who: who.Principal + " " + who.Session, Organization: string(b.Organization), Name: name, Homepage: homepage, ReturnTo: b.ReturnTo,
		Rights: github.Rights(b.Organization != ""),
	}, time.Now())
	if err != nil {
		return wire.AppForm{}, err
	}
	return wire.AppForm{EndsAt: f.EndsAt, URL: f.URL, Manifest: f.Manifest, State: f.State}, nil
}

func finishApp(ctx context.Context, o *Options, forms *appform.Forms, b *wire.FinishApp) (made wire.AppMade, location string, err error) {
	who, err := caller(ctx)
	if err != nil {
		return made, "", err
	}
	back, ok := forms.Take(who.Principal+" "+who.Session, string(b.State), time.Now())
	if !ok {
		return made, "", &httpwire.Error{Code: codes.AppFormEnded, Message: "no form of yours with this state is open"}
	}
	app, err := o.GitHub.FetchApp(ctx, masked.NewSecret(string(b.Code)))
	if err != nil {
		return made, "", notFetched(err, back)
	}
	key, err := keepApp(ctx, o, who, &app)
	if err != nil {
		cmp.Or(o.Log, slog.Default()).ErrorContext(ctx, "The key of a new GitHub App was not kept, so somebody has to make another one on the App's page", "app", app.App.Slug, "error", err)
		at := codes.AppAt{Page: cmp.Or(app.App.WebURL, pageOf(""))}
		if _, atGitHub := errors.AsType[*forgeapi.Error](err); atGitHub {
			at.Problem = accounts.ProblemOf(err)
		}
		return made, "", &httpwire.Error{Code: codes.AppKeyLost, Message: "the App was made, and its key could not be kept", Detail: at}
	}
	v, err := viewOf(ctx, o, wire.ConnectionKey(key))
	return wire.AppMade{Connection: v, InstallURL: cmp.Or(app.App.InstallURL, "https://github.com/apps/"+url.PathEscape(app.App.Slug)+"/installations/new")}, prefix + "/connections/" + key, err
}

func pageOf(organization string) string { return "https://github.com" + appform.Page(organization) }

// notFetched is what somebody hears whose code gave no key, and gives the form back where
// the code still counts.
func notFetched(err error, back func()) error {
	fe, ok := errors.AsType[*forgeapi.Error](err)
	switch {
	case ok && fe.Code == forgeapi.CodeGone:
		return &httpwire.Error{Code: codes.AppFormEnded, Message: "GitHub takes this code no more"}
	case ok && (fe.Code == forgeapi.CodeOutcomeUnknown || fe.Code == forgeapi.CodeAnswerMismatch || fe.Code == forgeapi.CodeAppKeyInvalid):
		return &httpwire.Error{Code: codes.AppKeyLost, Message: "GitHub has made the App, and its key did not arrive", Detail: codes.AppAt{Page: pageOf(""), Problem: accounts.ProblemOf(err)}}
	}
	back()
	return &httpwire.Error{Code: codes.AppNotFetched, Message: "GitHub did not answer with the App", Detail: codes.NotReached{Problem: accounts.ProblemOf(err)}}
}

// keepApp checks the App's key and saves it as one that somebody gives by hand, under the
// App's short name at GitHub.
func keepApp(ctx context.Context, o *Options, who forgewire.Caller, m *apps.Manifest) (key string, err error) {
	key = m.App.Slug
	_, taken, err := o.Store.Credential(ctx, key)
	if err != nil {
		return "", err
	}
	if taken || !health.ValidID(key) {
		key = "app-" + strconv.FormatInt(m.App.ID, 10)
	}
	d := &forgewire.Draft{
		Key: key, Connection: o.GitHub.Connection(),
		Credential: forgewire.Credential{App: &forgewire.AppKey{Issuer: strconv.FormatInt(m.App.ID, 10), PEM: m.Key}},
	}
	checked, err := o.GitHub.Connector().Check(ctx, who, d)
	if err != nil {
		return "", err
	}
	_, err = o.GitHub.Connector().Save(ctx, who, d, checked.Ticket, func(ctx context.Context, s *forgewire.Saving) error {
		return o.GitHub.SaveConnection(ctx, actor(ctx), s, m.App.Name)
	})
	if err == nil {
		o.GitHub.ReadAgain(key)
	}
	return key, err
}
