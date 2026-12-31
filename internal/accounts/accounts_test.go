package accounts

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/forgeapi/v3/creds/credstest"
	"github.com/cplieger/forgeapi/v3/github/githubtest"
	"github.com/cplieger/go/core/masked"
	"github.com/cplieger/go/core/sealed"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/manade/internal/accounts/accountstest"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/serving"
	"github.com/cplieger/manade/internal/settings"
	"github.com/cplieger/manade/internal/store"
)

const (
	alice, acme   = int64(1), int64(2)
	app, web, api = int64(11), int64(12), int64(21)
)

var (
	aliceOwner = forgeapi.Owner{Login: "alice", ForgeID: alice, Kind: forgeapi.OwnerUser}
	acmeOwner  = forgeapi.Owner{Login: "acme", ForgeID: acme, Kind: forgeapi.OwnerOrg}
)

// testKey is a throwaway App key, made once for each run.
var testKey = sync.OnceValue(func() []byte {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})
})

// rig is a store and a key file, with a GitHub that a test puts another in the
// place of.
type rig struct {
	t      *testing.T
	st     *store.Store
	gh     *githubtest.Fake
	keeper Keeper
	reader *Reader
	now    time.Time
}

func openStore(t *testing.T, dir string) *store.Store {
	t.Helper()
	st, err := store.Open(t.Context(), dir, store.Options{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func private(id int64, name string, owner forgeapi.Owner) *githubtest.Repo {
	return &githubtest.Repo{ID: id, Name: name, Owner: owner, Private: true}
}

// usual are a person with a private and a public repository and an organization
// with an internal one.
func usual() []*githubtest.Repo {
	internal := private(api, "api", acmeOwner)
	internal.Internal = true
	return []*githubtest.Repo{private(app, "app", aliceOwner), {ID: web, Name: "web", Owner: aliceOwner}, internal}
}

func newRig(t *testing.T) *rig {
	t.Helper()
	st := openStore(t, t.TempDir())
	t.Cleanup(func() { _ = st.Close() })
	r := &rig{
		t: t, st: st, now: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		keeper: Keeper{Store: st, Secrets: settings.NewSecrets(sealed.NewEphemeral())},
	}
	if err := st.Edit(t.Context(), "test", func(set *config.Settings) error {
		set.Repositories = map[string]config.Repository{config.RepositoryKey(app): {DefaultProfile: "default"}, config.RepositoryKey(web): {DefaultProfile: "default"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	r.reader = NewReader(&Options{
		Store: st, Custody: creds.NewCustody(r.keeper), Log: slog.New(slog.DiscardHandler),
	})
	r.reader.now = func() time.Time { return r.now }
	r.github(usual())
	return r
}

// github makes GitHub hold repos and nothing else, the App installed at the
// owners given.
func (r *rig) github(repos []*githubtest.Repo, installed ...forgeapi.Owner) {
	r.gh = githubtest.New(r.t, forgeapi.ProductGitHubCom)
	r.gh.SetUser(&githubtest.User{ID: alice, Login: "alice"})
	for _, repo := range repos {
		r.gh.AddRepo(repo)
	}
	r.gh.Apps.SetApp(&githubtest.App{ID: 5, Slug: "manade-app", ClientID: "Iv1.app"})
	for _, o := range installed {
		r.gh.Apps.AddInstallation(&githubtest.Installation{ID: 100 + o.ForgeID, Account: o})
	}
	conn, opts := r.gh.Connection()
	r.reader.conn, r.reader.opts = conn, append(opts, forgeapi.WithRetries(0))
}

func (r *rig) saveApp() {
	r.t.Helper()
	rec, err := creds.NewAppRecord(r.reader.conn, creds.AppCredential{ID: 5, Slug: "manade-app", ClientID: "Iv1.app", PEM: masked.NewSecret(string(testKey()))}, r.reader.opts...)
	if err != nil {
		r.t.Fatal(err)
	}
	accountstest.Put(r.t, r.st, r.keeper.Secrets, &store.Credential{Key: "app-key", Name: "my App", Kind: store.CredentialApp}, &rec)
}

func (r *rig) saveToken() {
	r.t.Helper()
	at, err := creds.DigestDestination(r.reader.conn, r.reader.opts...)
	if err != nil {
		r.t.Fatal(err)
	}
	rec := creds.Record{
		Family: forgeapi.FamilyGitHub, WebBaseURL: "https://github.com", Kind: forgeapi.CredKindStatic, Token: masked.NewSecret("test-token"),
		Issued: r.now, Binding: creds.NewBinding(), Destination: at,
	}
	accountstest.Put(r.t, r.st, r.keeper.Secrets, &store.Credential{Key: "token-key", Name: "my token", Kind: store.CredentialToken}, &rec)
}

// read runs a reading a minute later.
func (r *rig) read() {
	r.t.Helper()
	r.now = r.now.Add(time.Minute)
	keys, err := r.st.Credentials(r.t.Context())
	for i := range keys {
		err = errors.Join(err, r.reader.Read(r.t.Context(), &keys[i]))
	}
	if err != nil {
		r.t.Fatal(err)
	}
}

// want holds the accounts' problems, the repositories by owner and name, a
// public one with a star, and whom the pool serves.
func (r *rig) want(when string, problems map[string]string, repos []string, serves ...int64) {
	r.t.Helper()
	known, err := r.st.GitHub(r.t.Context())
	if err != nil {
		r.t.Fatal(err)
	}
	got, names := map[string]string{}, map[int64]string{}
	for _, a := range known.Accounts {
		got[a.Name], names[a.ID] = a.Problem, a.Name
	}
	if !maps.Equal(got, problems) {
		r.t.Errorf("%s: accounts %v, want %v", when, got, problems)
	}
	var list []string
	for _, repo := range known.Repositories {
		name := names[repo.Account] + "/" + repo.Name
		if !repo.Private {
			name += "*"
		}
		list = append(list, name)
	}
	if !slices.Equal(list, repos) {
		r.t.Errorf("%s: repositories %v, want %v", when, list, repos)
	}
	var ids []int64
	for _, row := range known.Serves {
		if !row.Out.IsZero() { // GitHub still has to take it out
			continue
		}
		ids = append(ids, row.Repository)
	}
	if !slices.Equal(ids, serves) {
		r.t.Errorf("%s: the pool serves %v, want %v", when, ids, serves)
	}
}

func (r *rig) problem(key string) string {
	r.t.Helper()
	c, found, err := r.st.Credential(r.t.Context(), key)
	if err != nil || !found {
		r.t.Fatalf("the key %s: %v, %v", key, found, err)
	}
	return c.Problem
}

// failing is a store whose saves can fail while its reads go on.
type failing struct {
	*store.Store
	fail atomic.Bool
}

var errSave = errors.New("test: the save failed")

func (f *failing) SaveConnection(ctx context.Context, by *store.Actor, c *store.Credential, expected int64) (bool, error) {
	if f.fail.Load() {
		return false, errSave
	}
	return f.Store.SaveConnection(ctx, by, c, expected)
}

func (f *failing) ResealCredential(ctx context.Context, key string, binding int64, text string) (bool, error) {
	if f.fail.Load() {
		return false, errSave
	}
	return f.Store.ResealCredential(ctx, key, binding, text)
}

// drop removes the key named key.
func drop(ctx context.Context, st *store.Store, key string) error {
	c, _, err := st.Credential(ctx, key)
	if err != nil {
		return err
	}
	_, err = st.RemoveConnection(ctx, &store.Actor{}, key, c.Binding)
	return err
}

func TestTheKeeper(t *testing.T) {
	credstest.TestKeeper(t, func(t *testing.T) credstest.Subject {
		dir := t.TempDir()
		f := &failing{Store: openStore(t, dir)}
		k := Keeper{Store: f, Secrets: settings.NewSecrets(sealed.NewEphemeral())}
		return credstest.Subject{
			Keeper: k,
			Put: func(ctx context.Context, key string, s creds.Stored) error {
				return accountstest.Save(ctx, f, k.Secrets, &store.Credential{Key: key, Name: key, Kind: store.CredentialToken, Binding: s.Binding}, s.Text)
			},
			Remove: func(ctx context.Context, key string) error { return drop(ctx, f.Store, key) },
			Spoil: func(ctx context.Context, key string) error {
				return f.DB().Save(ctx, func(ctx context.Context, tx *sqlitestore.Tx) error {
					_, err := tx.ExecContext(ctx, `update connections set sealed_text = null where key = ?`, key)
					return err
				})
			},
			FailSaves: func(fail bool) error { f.fail.Store(fail); return nil },
			Reopen: func() (creds.Keeper, error) {
				if err := f.Close(); err != nil {
					return nil, err
				}
				f.Store = openStore(t, dir)
				return k, nil
			},
			Bytes: func() (all []byte, err error) {
				err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
					if err != nil || d.IsDir() {
						return err
					}
					b, err := os.ReadFile(path)
					all = append(all, b...)
					return err
				})
				return all, err
			},
			Close: func() error { return f.Close() },
		}
	})
}

func TestAnAppReachesEachAccountItIsInstalledAt(t *testing.T) {
	r := newRig(t)
	r.github(usual(), aliceOwner, acmeOwner)
	r.saveApp()
	r.read()
	fine := map[string]string{"alice": "", "acme": ""}
	r.want("both", fine, []string{"alice/app", "alice/web*", "acme/api"}, app)

	r.github(usual(), acmeOwner)
	r.read()
	r.want("taken off alice", map[string]string{"alice": ProblemNotInstalled, "acme": ""}, []string{"alice/app", "alice/web*", "acme/api"}, app)

	r.github([]*githubtest.Repo{private(app, "renamed", aliceOwner), private(web, "web", aliceOwner)}, aliceOwner, acmeOwner)
	r.read()
	r.want("back, one renamed, one private now, one gone", fine, []string{"alice/renamed", "alice/web"}, app, web)

	r.github([]*githubtest.Repo{private(app, "app", acmeOwner)}, aliceOwner, acmeOwner)
	r.read()
	r.want("moved", fine, []string{"acme/app"}, app)
}

// A long reading shows that it goes on: when it begins, and before each account, once the
// one before is saved.
func TestAReadingTellsEachAccount(t *testing.T) {
	r := newRig(t)
	r.github(usual(), aliceOwner, acmeOwner)
	r.saveApp()
	var saved []int
	r.reader.step = func() {
		known, err := r.st.GitHub(t.Context())
		if err != nil {
			t.Error(err)
		}
		saved = append(saved, len(known.Accounts))
	}
	r.read()
	if !slices.Equal(saved, []int{0, 0, 1}) {
		t.Errorf("accounts saved at each step: %v, want 0, 0 and 1", saved)
	}
}

func TestATokenReachesTheOwnersOfItsRepositories(t *testing.T) {
	r := newRig(t)
	r.saveToken()
	r.read()
	fine := map[string]string{"alice": "", "acme": ""}
	r.want("both", fine, []string{"alice/app", "alice/web*", "acme/api"}, app)
	known, err := r.st.Accounts(t.Context())
	if err != nil || len(known) != 2 || !known[0].Organization || known[1].Organization {
		t.Errorf("accounts %+v, %v; want acme an organization and alice none", known, err)
	}
	r.github(usual()[:2])
	r.read()
	r.want("no access to acme any more", map[string]string{"alice": "", "acme": problemNotReached}, []string{"alice/app", "alice/web*"}, app)
	r.github(nil)
	r.read()
	if got := r.problem("token-key"); got != problemNobody {
		t.Errorf("a token that reaches nothing says %q, want %q", got, problemNobody)
	}
}

// The token came first, so its accounts stay with it, and the App says why it has
// none.
func TestASecondKeyIsToldThatTheAccountsHaveOne(t *testing.T) {
	r := newRig(t)
	r.github(usual(), aliceOwner, acmeOwner)
	r.saveToken()
	r.read()
	r.saveApp()
	r.read()
	known, err := r.st.Accounts(t.Context())
	if err != nil || len(known) != 2 || known[0].Credential != "token-key" || known[1].Credential != "token-key" {
		t.Errorf("accounts %+v, %v; want both with the token", known, err)
	}
	if app, token := r.problem("app-key"), r.problem("token-key"); app != store.ProblemOthers || token != "" {
		t.Errorf("the App says %q and the token %q, want %q and nothing", app, token, store.ProblemOthers)
	}
	if err := drop(t.Context(), r.st, "token-key"); err != nil {
		t.Fatal(err)
	}
	r.read()
	known, err = r.st.Accounts(t.Context())
	if err != nil || len(known) != 2 || known[0].Credential != "app-key" || known[1].Credential != "app-key" || r.problem("app-key") != "" {
		t.Errorf("accounts %+v, %v, the App says %q; want both with the App", known, err, r.problem("app-key"))
	}
}

// A key takes an account with what GitHub says now, and not where GitHub refuses it.
func TestAnAccountGoesToTheKeyThatReachesItNow(t *testing.T) {
	r := newRig(t)
	r.github(usual(), aliceOwner, acmeOwner)
	r.saveApp()
	r.read()
	r.saveToken()
	r.read()
	token, _, err := r.st.Credential(t.Context(), "token-key")
	if err != nil {
		t.Fatal(err)
	}
	take := func(when string, number int64, want bool, problem, keyOfAcme string) {
		t.Helper()
		if ok, why, err := r.reader.Take(t.Context(), &store.Actor{}, &token, number); ok != want || (why != "") != (problem != "") || err != nil {
			t.Errorf("%s: %v, %q, %v; want %v, %q", when, ok, why, err, want, problem)
		}
		if known, err := r.st.Accounts(t.Context()); err != nil || len(known) != 2 || known[0].Name != "acme" || known[0].Credential != keyOfAcme || known[1].Credential != "app-key" {
			t.Errorf("%s: accounts %+v, %v; want acme with %s", when, known, err, keyOfAcme)
		}
	}
	take("an account it does not reach", 77, false, "", "app-key")
	r.gh.Answer("GET /user/repos", http.StatusUnauthorized, nil, `{"message":"Bad credentials"}`)
	take("the key is refused", acme, false, "refused", "app-key")
	r.github(append(usual(), private(22, "new", acmeOwner)), aliceOwner, acmeOwner)
	take("it works again", acme, true, "", "token-key")
	r.want("taken", map[string]string{"alice": "", "acme": ""}, []string{"alice/app", "alice/web*", "acme/api", "acme/new"}, app)
	if got := r.problem("token-key"); got != "" {
		t.Errorf("the token says %q, want nothing", got)
	}
	r.read()
	c, err := r.st.Connections(t.Context())
	if err != nil || len(c.Also) != 2 || c.Also[0].Credential != "app-key" || c.Also[0].ID != acme || c.Also[1].Credential != "token-key" || c.Also[1].ID != alice {
		t.Errorf("reached too: %+v, %v; want acme by the App and alice by the token", c.Also, err)
	}
}

// What GitHub answered for a text that was taken away meanwhile is not saved.
func TestAReadingWhoseKeyGoesSavesNothing(t *testing.T) {
	r := newRig(t)
	r.saveToken()
	key, _, err := r.st.Credential(t.Context(), "token-key")
	if err != nil {
		t.Fatal(err)
	}
	began, err := r.reader.begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found, err := r.reader.reach(t.Context(), &key, began)
	if err != nil || len(found) != 2 {
		t.Fatalf("reached %+v, %v; want alice and acme", found, err)
	}
	if err := drop(t.Context(), r.st, "token-key"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.reader.save(t.Context(), &key, found, began); err != nil {
		t.Fatal(err)
	}
	r.want("the key gone", map[string]string{}, nil)
}

// An App is read while somebody installs it at a second account and gives it that: the
// reading knows only the first, and takes nothing back.
func TestAHandoverBesideAReadingStays(t *testing.T) {
	r := newRig(t)
	r.saveToken()
	r.read()
	r.github(usual(), aliceOwner)
	r.saveApp()
	key, _, err := r.st.Credential(t.Context(), "app-key")
	if err != nil {
		t.Fatal(err)
	}
	began, err := r.reader.begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found, err := r.reader.reach(t.Context(), &key, began)
	if err != nil || len(found) != 1 {
		t.Fatalf("reached %+v, %v; want alice", found, err)
	}
	r.github(usual(), aliceOwner, acmeOwner)
	if ok, why, err := r.reader.Take(t.Context(), &store.Actor{}, &key, acme); !ok || err != nil {
		t.Fatalf("Take = %v, %q, %v; want acme taken", ok, why, err)
	}
	if _, err := r.reader.save(t.Context(), &key, found, began); err != nil {
		t.Fatal(err)
	}
	r.want("after the reading", map[string]string{"alice": "", "acme": ""}, []string{"alice/app", "alice/web*", "acme/api"}, app)
	if c, err := r.st.Connections(t.Context()); err != nil || c.Accounts[0].Credential != "app-key" || c.Accounts[0].Installation != 102 {
		t.Errorf("acme %+v, %v; want it with the App", c.Accounts[0], err)
	}
}

// A key names what GitHub has against it at an account that another key serves, and
// that one stays.
func TestAnAccountThatAKeyMayNotReadYet(t *testing.T) {
	r := newRig(t)
	r.saveToken()
	r.read()
	r.github(usual())
	r.gh.Apps.AddInstallation(&githubtest.Installation{ID: 102, Account: acmeOwner, SuspendedAt: r.now, Permissions: map[string]string{"actions": "read", "actions_variables": "write"}})
	r.saveApp()
	r.read()
	c, err := r.st.Connections(t.Context())
	if err != nil || len(c.Also) != 1 || c.Also[0].ID != acme || c.Also[0].Problem != problemSuspended || !slices.Equal(c.Also[0].Missing, []string{"administration:write"}) {
		t.Errorf("reached too: %+v, %v; want acme, suspended, without the right to its repositories' runners", c.Also, err)
	}
	key, _, err := r.st.Credential(t.Context(), "app-key")
	if err != nil {
		t.Fatal(err)
	}
	if ok, why, err := r.reader.Take(t.Context(), &store.Actor{}, &key, acme); ok || why == "" || err != nil {
		t.Errorf("Take = %v, %q, %v; want it refused with the reason", ok, why, err)
	}
}

// The rights that an App lacks stand at each account, by what manade does there.
func TestAnAccountNamesTheRightsItsAppLacks(t *testing.T) {
	r := newRig(t)
	r.github(usual())
	for owner, held := range map[*forgeapi.Owner]map[string]string{
		&aliceOwner: {"administration": "write", "actions": "read", "actions_variables": "write"},
		&acmeOwner:  {"organization_self_hosted_runners": "write", "actions": "read"},
	} {
		r.gh.Apps.AddInstallation(&githubtest.Installation{ID: 100 + owner.ForgeID, Account: *owner, Permissions: held})
	}
	r.saveApp()
	r.read()
	known, err := r.st.Accounts(t.Context())
	if err != nil || len(known) != 2 || !slices.Equal(known[0].Missing, []string{"organization_plan:read", "actions_variables:write"}) || len(known[1].Missing) != 0 {
		t.Errorf("accounts %+v, %v; want acme without its plan and variables, and alice with all", known, err)
	}
}

// Runner groups serve an organization on a paid plan with a key that may manage its runners.
// In every other case each repository is served by itself, which needs another right.
func TestWhichOrganizationsAreServedByGroups(t *testing.T) {
	const plan, runners = "organization_plan", "organization_self_hosted_runners"
	usually := []string{"administration:write", "actions:read", "actions_variables:write"}
	for name, tc := range map[string]struct {
		plan    string
		held    map[string]string // of the App, nil for a token
		refused string            // a route at GitHub that the token may not ask
		want    serving.GroupUse
		missing []string
	}{
		"an App on a paid plan":             {plan: "team", held: map[string]string{plan: "read", runners: "write"}, want: serving.GroupsUsed, missing: usually[1:]},
		"an App without the right":          {plan: "team", held: map[string]string{plan: "read", runners: "read"}, want: serving.GroupsNoRight, missing: usually},
		"an App on the free plan":           {plan: "free", held: map[string]string{plan: "read", runners: "write"}, want: serving.GroupsNotInPlan, missing: usually},
		"an App that may not read the plan": {plan: "team", held: map[string]string{runners: "write"}, want: serving.GroupsUnknown, missing: append([]string{plan + ":read"}, usually[1:]...)},
		"an App that needs no groups":       {plan: "team", held: map[string]string{runners: "write", "administration": "write"}, want: serving.GroupsUnknown, missing: usually[1:]},
		"a token on a paid plan":            {plan: "enterprise", want: serving.GroupsUsed},
		"a token on the free plan":          {plan: "free", want: serving.GroupsNotInPlan},
		"a token of somebody else":          {plan: "", want: serving.GroupsUnknown},
		"a token that manages no runners":   {plan: "team", refused: "GET /orgs/acme/actions/runner-groups", want: serving.GroupsNoRight},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.github(usual())
			r.gh.Owners.Add(acmeOwner)
			r.gh.Owners.SetPlan("acme", tc.plan)
			r.gh.Actions.AddRunnerGroup("acme", &githubtest.RunnerGroup{ID: 1, Name: "Default", Visibility: "all", Default: true})
			if tc.refused != "" {
				r.gh.Answer(tc.refused, http.StatusForbidden, nil, `{"message":"Resource not accessible by personal access token"}`)
			}
			if tc.held == nil {
				r.saveToken()
			} else {
				r.gh.Apps.AddInstallation(&githubtest.Installation{ID: 102, Account: acmeOwner, Permissions: tc.held})
				r.saveApp()
			}
			r.read()
			known, err := r.st.Accounts(t.Context())
			if err != nil || len(known) == 0 || known[0].Name != "acme" || known[0].Problem != "" || known[0].Groups != tc.want || !slices.Equal(known[0].Missing, tc.missing) {
				t.Errorf("accounts %+v, %v; want acme with %q, lacking %v", known, err, tc.want, tc.missing)
			}
			if alice := known[len(known)-1]; alice.Name == "alice" && alice.Groups != "" {
				t.Errorf("a person has %q, want nothing", alice.Groups)
			}
		})
	}
}

// A plan that cannot be read for a while changes nothing: an organization that went from one
// way to the other and back would lose the jobs that wait at the first.
func TestAPlanThatCannotBeReadChangesNothing(t *testing.T) {
	for name, save := range map[string]func(*rig){"a token": (*rig).saveToken, "an App": (*rig).saveApp} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.gh.Owners.Add(acmeOwner)
			r.gh.Owners.SetPlan("acme", "team")
			r.gh.Actions.AddRunnerGroup("acme", &githubtest.RunnerGroup{ID: 1, Name: "Default", Visibility: "all", Default: true})
			r.gh.Apps.AddInstallation(&githubtest.Installation{ID: 102, Account: acmeOwner, Permissions: map[string]string{"organization_plan": "read", "organization_self_hosted_runners": "write", "actions": "read"}})
			save(r)
			r.read()
			was, err := r.st.Accounts(t.Context())
			if err != nil || was[0].Groups != serving.GroupsUsed || was[0].Problem != "" {
				t.Fatalf("accounts %+v, %v; want acme served by groups", was, err)
			}
			r.gh.Answer("GET /orgs/acme", http.StatusInternalServerError, nil, `{}`)
			r.read()
			fresh := newRig(t) // which has never read the plan
			fresh.gh = r.gh
			fresh.reader.conn, fresh.reader.opts = r.reader.conn, r.reader.opts
			save(fresh)
			fresh.read()
			if first, err := fresh.st.Accounts(t.Context()); err != nil || !slices.Equal(first[0].Missing, was[0].Missing) {
				t.Errorf("accounts %+v, %v; want acme lacking %v alone, since the key has the right to the plan", first, err, was[0].Missing)
			}
			if now, err := r.st.Accounts(t.Context()); err != nil || now[0].Groups != serving.GroupsUsed || now[0].Problem == "" || !slices.Equal(now[0].Missing, was[0].Missing) {
				t.Errorf("accounts %+v, %v; want acme served by groups as before, lacking %v, with the reason", now, err, was[0].Missing)
			}
		})
	}
}

// What was read before stays while GitHub cannot be asked, and the reason stands
// beside it.
func TestAReadingThatFailsChangesNothing(t *testing.T) {
	list := []string{"alice/app", "alice/web*", "acme/api"}
	setup := func(t *testing.T) *rig {
		r := newRig(t)
		r.github(usual(), aliceOwner, acmeOwner)
		r.saveApp()
		r.read()
		return r
	}
	t.Run("the App is refused", func(t *testing.T) {
		r := setup(t)
		r.gh.Answer("GET /app/installations", http.StatusUnauthorized, nil, `{"message":"Bad credentials"}`)
		r.read()
		r.want("refused", map[string]string{"alice": "", "acme": ""}, list, app)
		if got := r.problem("app-key"); got == "" {
			t.Error("the key says nothing of its refusal")
		}
	})
	t.Run("one account breaks off", func(t *testing.T) {
		r := setup(t)
		r.gh.Answer("GET /installation/repositories", http.StatusInternalServerError, nil, `{}`)
		r.read()
		r.want("broken off", map[string]string{"alice": problemUnread, "acme": problemUnread}, list, app)
	})
	t.Run("suspended", func(t *testing.T) {
		r := setup(t)
		r.github(usual(), acmeOwner)
		r.gh.Apps.AddInstallation(&githubtest.Installation{ID: 101, Account: aliceOwner, SuspendedAt: r.now})
		r.read()
		r.want("suspended", map[string]string{"alice": problemSuspended, "acme": ""}, list, app)
	})
	t.Run("the key came out of a backup", func(t *testing.T) {
		r := setup(t)
		r.reader.custody = creds.NewCustody(Keeper{Store: r.st, Secrets: settings.NewSecrets(sealed.NewEphemeral())})
		r.read()
		r.want("no key", map[string]string{"alice": "", "acme": ""}, list, app)
		if got := r.problem("app-key"); got != problemReconnect {
			t.Errorf("the key's problem is %q, want %q", got, problemReconnect)
		}
	})
}
