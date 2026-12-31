package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/cplieger/access/account"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/api"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/signin"
	"github.com/cplieger/manade/internal/store"
)

const (
	// fixedName is a name the certificate always has. No public DNS answers it.
	fixedName = "manade.internal"
	// hstsFor is the shortest time httpserver's gates take.
	hstsFor = 365 * 24 * time.Hour
	// apiWait bounds the wait for the people's last saves at the end.
	apiWait = 10 * time.Second
)

// codeAccountsUnavailable is access's: the file of the people cannot be read.
const codeAccountsUnavailable errcode.Code = "accounts_unavailable"

// apiPorts are the product API's two ports: the one over HTTPS, and the plain one that
// leads there.
type apiPorts struct {
	people       *signin.Service // nil where nobody can sign in
	trusted      *httpserver.TrustedProxies
	certs        *httpserver.Certs
	https, plain httpserver.Served
	// calls are nil where nobody can sign in.
	calls *api.API
}

// openAPI opens both ports, for calls that act on what on holds beside the store. Where the file of the people or its key does not open they
// answer that nobody can sign in, and where the certificates do not there are none: a new
// start would repair neither, and the jobs run all the same.
func openAPI(ctx context.Context, r *cpRun, st *store.Store, secrets *settings.Secrets, saved *copies, on *api.Options) (p *apiPorts, err error) {
	p = &apiPorts{}
	defer func() {
		if err != nil {
			err = errors.Join(err, p.close(ctx))
		}
	}()
	a, names, err := p.api(ctx, r, st, secrets, saved, on)
	if err != nil {
		return p, err
	}
	p.trusted, _ = httpserver.NewTrustedProxies(ctx, nil, r.log)
	hosts, _ := httpserver.NewAuthorities(nil, nil)
	if p.certs, err = httpserver.OpenCerts(ctx, httpserver.CertConfig{
		Dir: filepath.Join(r.cfg.DataDir, "tls"), TrustBundleFile: filepath.Join(r.cfg.DataDir, "tls-public", "bundle.pem"),
		FixedName: fixedName, Logger: r.log,
	}, hosts); err != nil {
		r.log.Error("api.certificates.open_failed", "detail", "nobody reaches the API until the certificates in DATA_DIR/tls are repaired and the control plane restarts; the jobs run on", "error", err)
		return p, nil
	}
	if p.https.Listener, err = listenAPI(ctx, httpserver.ListenSetting{Name: "LISTEN_ADDR", Addr: r.cfg.Addr}, p.certs); err != nil {
		return p, err
	}
	if p.plain.Listener, err = listenPlain(ctx, httpserver.ListenSetting{Name: "PLAIN_LISTEN_ADDR", Addr: r.cfg.PlainAddr}); err != nil {
		return p, err
	}
	gates := httpserver.GateConfig{
		Certs: p.certs, Trusted: p.trusted, CredentialNames: func() httpserver.CredentialNames { return names },
		Security: []httpserver.SecurityOption{httpserver.WithCSP("default-src 'none'; frame-ancestors 'none'"), httpserver.WithReferrerPolicy("no-referrer")},
		HSTS:     httpserver.HSTS{MaxAge: hstsFor}, Errors: httpwire.ListenerResponder(codes.Catalog), Logger: r.log,
	}
	var routes http.Handler = a
	if a == nil {
		routes = http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			codes.Catalog.WriteError(w, q, &httpwire.Error{Code: codeAccountsUnavailable, Message: "nobody can sign in, since the accounts or their key did not open at the start; the log of manade says which"})
		})
	} else {
		p.calls, gates.Errors = a, httpwire.ListenerResponder(codes.Catalog, a.API)
	}
	port, err := portOf(p.https.Listener)
	if err != nil {
		return p, err
	}
	https, err1 := httpserver.HTTPSGate(gates)
	plain, err2 := httpserver.HTTPGate(gates, port)
	if err := errors.Join(err1, err2); err != nil {
		return p, err
	}
	p.https.Server, p.plain.Server = productServer(routes, gates.Errors, https), productServer(routes, gates.Errors, plain)
	return p, nil
}

// api answers the calls and the names of the credentials they take, no calls where
// nobody can sign in.
func (p *apiPorts) api(ctx context.Context, r *cpRun, st *store.Store, secrets *settings.Secrets, saved *copies, on *api.Options) (*api.API, httpserver.CredentialNames, error) {
	db, err := st.People()
	var people *signin.Service
	if err == nil {
		people, err = signin.Open(ctx, &signin.Options{DB: db, Secrets: secrets, Older: saved.calls.Found, Log: r.log})
	}
	if err != nil {
		r.log.Error("signin.accounts.open_failed", "detail", "nobody can sign in and no key works until this is repaired and the control plane restarts; the jobs run on", "error", err)
		return nil, httpserver.CredentialNames{}, nil
	}
	p.people = people
	return api.New(&api.Options{People: people, Store: st, Secrets: secrets, GitHub: on.GitHub, Pool: on.Pool, Joining: on.Joining, Status: on.Status, Backups: saved.calls, Started: on.Started, Version: version, Log: r.log})
}

func productServer(routes http.Handler, errs httpserver.ErrorResponder, gate httpserver.Middleware) *http.Server {
	s := httpserver.New(httpserver.Chain(routes, httpserver.Logging(), httpserver.Recoverer(httpserver.WithRecoverResponder(errs)), gate))
	s.ReadTimeout, s.WriteTimeout = 30*time.Second, 60*time.Second
	return s
}

func portOf(l net.Listener) (int, error) {
	_, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(port)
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
func (p *apiPorts) serving() bool { return p.people != nil && p.https.Server != nil }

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

// facts are those of the certificates, nil where there are none.
func (p *apiPorts) facts() *httpserver.CertFacts {
	if p.certs == nil {
		return nil
	}
	return new(p.certs.Facts())
}

// where is the ports for the log.
func (p *apiPorts) where() []any {
	if p.https.Server == nil {
		return nil
	}
	return []any{"https", p.https.Listener.Addr().String(), "http", p.plain.Listener.Addr().String()}
}

// run serves both ports until ctx ends or one fails.
func (p *apiPorts) run(ctx context.Context) error {
	if p.https.Server == nil {
		return nil
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var wg sync.WaitGroup
	errs := make([]error, 3)
	for i, s := range []httpserver.Served{p.https, p.plain} {
		wg.Go(func() {
			defer stop()
			errs[i] = httpserver.Run(ctx, s.Server, s.Listener)
		})
	}
	if p.calls != nil {
		wg.Go(func() { p.calls.Watch(ctx) })
		wg.Go(func() {
			<-ctx.Done()
			ends, cancel := context.WithTimeout(context.WithoutCancel(ctx), apiWait)
			defer cancel()
			errs[2] = p.calls.Shutdown(ends) // the lines that a page keeps open, for which the servers would wait
		})
	}
	wg.Wait()
	return errors.Join(errs...)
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
	for _, l := range []net.Listener{p.https.Listener, p.plain.Listener} {
		if l != nil {
			_ = l.Close() // run may have closed it
		}
	}
	if p.certs != nil {
		errs = append(errs, p.certs.Close())
	}
	if p.trusted != nil {
		errs = append(errs, p.trusted.Close())
	}
	if p.people != nil {
		errs = append(errs, p.people.Close(ctx))
	}
	return errors.Join(errs...)
}
