package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/cplieger/access/accessadmin"
	"github.com/cplieger/access/account"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/storecmd"
	"github.com/cplieger/manade/internal/api"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/status"
	"github.com/cplieger/manade/internal/store"
)

// apiWait bounds the wait for the people's last saves at the end.
const apiWait = 10 * time.Second

// codeAccountsUnavailable is access's: the file of the people cannot be read.
const codeAccountsUnavailable errcode.Code = "accounts_unavailable"

// apiPorts are the product API's two ports: the one over HTTPS, and the plain one that
// leads there.
type apiPorts struct {
	people *signin.Service   // nil where nobody can sign in
	ports  *httpserver.Ports // nil where the certificates do not open
	site   httpserver.Site
	// calls are nil where nobody can sign in, and why says which file does not open where it
	// is for that.
	calls *api.API
	why   error
}

// openAPI opens both ports, for calls that act on what on holds beside the store. Where the
// file of the people or its key does not open, or st is nil, they answer that nobody can sign
// in, and where the certificates do not there are none: a new start would repair neither, and
// the jobs run all the same.
func openAPI(ctx context.Context, r *cpRun, st *store.Store, secrets *settings.Secrets, saved *copies, on *api.Options) (*apiPorts, error) {
	p := &apiPorts{}
	names, err := p.api(ctx, r, st, secrets, saved, on)
	if err == nil {
		c := &httpserver.PortsConfig{Name: appName, DataDir: r.cfg.DataDir, Addrs: httpserver.PortAddrs{HTTPS: r.cfg.Addr, Plain: r.cfg.PlainAddr}, Logger: r.log}
		if st == nil {
			p.ports, err = httpserver.OpenPorts(ctx, c)
		} else {
			p.ports, err = st.SignIn().Reach.OpenPorts(ctx, c)
		}
		r.ports.Store(p.ports)
	}
	if errors.Is(err, httpserver.ErrPortsCertificates) {
		r.log.Error("api.certificates.open_failed", "detail", "nobody reaches the API until the certificates in DATA_DIR/tls are repaired and the control plane restarts; the jobs run on", "error", err)
		return p, nil
	}
	if err != nil {
		return p, errors.Join(err, p.close(ctx))
	}
	p.site = httpserver.Site{
		CredentialNames: func() httpserver.CredentialNames { return names }, Errors: httpwire.ListenerResponder(codes.Catalog),
		Log: []httpserver.LogOption{httpserver.WithRecordRouteMetric(r.metrics.RecordHTTP), httpserver.WithPathValue("name", r.named)},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			text := "nobody can sign in, since the accounts did not open at the start; the log of manade says why"
			if p.why != nil {
				text = "nobody can sign in, since the store does not open: " + storecmd.Explain(appName, p.why)
			}
			codes.Catalog.WriteError(w, q, &httpwire.Error{Code: codeAccountsUnavailable, Message: text})
		}),
	}
	if a := p.calls; a != nil {
		p.site.Handler, p.site.Errors = a, httpwire.ListenerResponder(codes.Catalog, a.API)
		p.site.Drain = func(ctx context.Context) { // the lines that a page keeps open
			if err := a.Shutdown(ctx); err != nil {
				r.log.Error("api.service.close_failed", "error", err)
			}
		}
	}
	return p, nil
}

// api makes the calls, none where nobody can sign in, and answers the names of the
// credentials they take.
func (p *apiPorts) api(ctx context.Context, r *cpRun, st *store.Store, secrets *settings.Secrets, saved *copies, on *api.Options) (names httpserver.CredentialNames, err error) {
	if st == nil {
		return names, nil
	}
	db, err := st.People()
	p.why = err
	var people *signin.Service
	if err == nil {
		people, err = signin.Open(ctx, &signin.Options{DB: db, Settings: st.SignIn(), Secrets: secrets, Visitor: r.visitor, Log: r.log})
	}
	if err != nil {
		r.log.Error("signin.accounts.open_failed", "detail", "nobody can sign in and no key works until this is repaired and the control plane restarts; the jobs run on", "error", err)
		return names, nil
	}
	p.people = people
	p.calls, names, err = api.New(&api.Options{People: people, Store: st, Secrets: secrets, GitHub: on.GitHub, Pool: on.Pool, Joining: on.Joining, Status: on.Status, Backups: saved.calls, Started: on.Started, Version: version, Log: r.log})
	return names, err
}

// accounts answers the people for the commands on the server, nil where their file or its
// key does not open.
func (p *apiPorts) accounts() *account.Service {
	if p.people == nil {
		return nil
	}
	return p.people.Service
}

// serving reports that people and programs can use the API.
func (p *apiPorts) serving() bool { return p.people != nil && p.ports != nil }

// signsIn reports that somebody can sign in, which before the first setup, and after a backup
// of lost accounts has come back, nobody can. Accounts that cannot be read count as nobody.
func (p *apiPorts) signsIn() bool {
	if !p.serving() {
		return false
	}
	is, err := p.people.State(context.Background(), account.Client{})
	return err == nil && !is.SetupRequired
}

// whileServing answers what load does, and nil while nobody can sign in, who could look at
// what goes.
func (p *apiPorts) whileServing(load func() *config.Config) func() *config.Config {
	return func() *config.Config {
		if !p.serving() {
			return nil
		}
		return load()
	}
}

// facts adds to f how the ports, the sign-in and its key file are. st and keys are nil where
// not even the accounts open.
func (p *apiPorts) facts(ctx context.Context, st *store.Store, keys *keyFile, f *status.Facts) *status.Facts {
	f.APIClosed = !p.serving()
	if p.ports != nil {
		f.Ports = p.ports.Conditions()
	}
	if keys != nil {
		f.KeyFile = keys.wrong()
	}
	if st != nil {
		f.Store, f.Unasked = st.Conditions(ctx)
	} else {
		for _, file := range []string{store.File, store.AccountsFile} {
			f.Store = append(f.Store, sqlitestore.Unreadable(file, time.Time{}, store.Unopened(p.why, file)))
		}
	}
	if p.people != nil {
		var err error
		if f.SignIn, err = st.SignIn().Conditions(ctx); err != nil {
			f.Unasked = append(f.Unasked, signin.ConditionCodes().Names()...)
		}
	}
	return f
}

// sayFirst logs how the first person gets in, while nobody has an account.
func (p *apiPorts) sayFirst(ctx context.Context, st *store.Store, log *slog.Logger) {
	if !p.serving() {
		return
	}
	at := st.SignIn().Address(ctx)
	if at == "" {
		_, port, _ := net.SplitHostPort(p.ports.Addrs().HTTPS)
		at = "https://<address of this machine>:" + port
	}
	accessadmin.LogSetup(ctx, log, p.people.Service, "docker exec "+appName+" /"+appName, at)
}

// where is the ports for the log.
func (p *apiPorts) where() []any {
	if p.ports == nil {
		return nil
	}
	at := p.ports.Addrs()
	return []any{"https", at.HTTPS, "http", at.Plain}
}

// run serves both ports until ctx ends or one fails.
func (p *apiPorts) run(ctx context.Context) error {
	if p.ports == nil {
		return nil
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var watching sync.WaitGroup
	if p.calls != nil {
		watching.Go(func() { p.calls.Watch(ctx) })
	}
	err := p.ports.Run(ctx, &p.site)
	stop()
	watching.Wait()
	return err
}

// end is close for a control plane that stops.
func (p *apiPorts) end(ctx context.Context, log *slog.Logger) {
	if err := p.close(ctx); err != nil {
		log.Error("api.service.close_failed", "error", err)
	}
}

// close ends what openAPI opened and run did not close.
func (p *apiPorts) close(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), apiWait)
	defer cancel()
	var errs []error
	if p.ports != nil {
		errs = append(errs, p.ports.Close())
	}
	if p.people != nil {
		errs = append(errs, p.people.Close(ctx))
	}
	return errors.Join(errs...)
}
