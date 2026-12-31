package api

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/cplieger/access"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/store"
	"github.com/cplieger/manade/internal/wire"
)

type accountCall = httpwire.Call[wire.GitHubAccountParams, httpwire.None, httpwire.None, httpwire.None]

func atGitHub(o *Options) ([]httpwire.Endpoint, []httpwire.Binding) {
	params, view := reflect.TypeFor[wire.GitHubAccountParams](), reflect.TypeFor[wire.GitHubAccountView]()
	const one = "/accounts/{id}"
	rows := []httpwire.Endpoint{
		{
			Name: "accounts.list", Method: http.MethodGet, Path: "/accounts", Access: scoped(access.RightView), List: true, Searches: []string{fieldName}, Changes: []string{listAccounts},
			Summary: "List the accounts at GitHub", Description: "Answers each person and organization by name whose repositories a key for GitHub reaches, and whether manade serves all of them or the chosen ones.",
			Query: reflect.TypeFor[wire.GitHubAccountsQuery](), Response: reflect.TypeFor[httpwire.List[wire.GitHubAccountView]](),
		},
		{
			Name: "accounts.get", Method: http.MethodGet, Path: one, Access: scoped(access.RightView), Changes: []string{listAccounts},
			Summary: "Read an account at GitHub", Description: "Answers one account, by GitHub's number of it, as accounts.list does.",
			Params: params, Response: view, Codes: []errcode.Code{codes.AccountNotFound},
		},
		{
			Name: "accounts.save", Method: http.MethodPut, Path: one, Access: scoped(access.RightSettings), IfMatch: true,
			Summary: "Save an account at GitHub", Description: "Saves whether manade runs the jobs of every private repository of an account, with one usual kind of job. A new repository is served once the key has read it, within minutes. What somebody saved for a repository itself comes first, and stays when all_repositories is false again. The others leave then as with repositories.save.",
			Params: params, Request: reflect.TypeFor[wire.SaveGitHubAccount](), Response: view, Codes: saves(codes.AccountNotFound),
		},
	}
	for i := range rows {
		rows[i].Owners = entryOwners()
	}
	return rows, []httpwire.Binding{
		httpwire.Bind("accounts.list", func(ctx context.Context, c httpwire.Call[httpwire.None, wire.GitHubAccountsQuery, httpwire.None, httpwire.None]) (httpwire.List[wire.GitHubAccountView], error) {
			all, err := accountViews(ctx, o)
			if err != nil {
				return httpwire.List[wire.GitHubAccountView]{}, err
			}
			all = slices.DeleteFunc(all, func(a wire.GitHubAccountView) bool { return !c.Query.Q.Finds(a.Name) })
			return page(c, "accounts.list", all, func(v *wire.GitHubAccountView) string { return fmt.Sprintf("%s %020d", v.Name, v.ID) })
		}),
		httpwire.Bind("accounts.get", func(ctx context.Context, c accountCall) (wire.GitHubAccountView, error) {
			return accountView(ctx, o, c.Params.ID)
		}),
		httpwire.Bind("accounts.save", func(ctx context.Context, c httpwire.Call[wire.GitHubAccountParams, httpwire.None, wire.SaveGitHubAccount, httpwire.None]) (wire.GitHubAccountView, error) {
			return saveAccount(ctx, o, c.Params.ID, c.IfMatch, &c.Body.Value)
		}),
	}
}

func saveAccount(ctx context.Context, o *Options, id wire.GitHubID, tag string, v *wire.GitHubAccountSettings) (wire.GitHubAccountView, error) {
	key := config.AccountKey(int64(id))
	err := saveEntry(ctx, o, &store.EntryEdit{Entry: accountEntry(key), Whole: true, Tag: tag}, func(set *config.Settings) error {
		if !v.AllRepositories {
			delete(set.Accounts, key)
			return nil
		}
		if set.Accounts == nil {
			set.Accounts = map[string]config.Repository{}
		}
		set.Accounts[key] = config.Repository{DefaultProfile: v.DefaultProfile, WriteVariable: v.WriteVariable}
		return nil
	})
	if err != nil && (v.AllRepositories || !isMissing(err)) {
		return wire.GitHubAccountView{}, err
	}
	a, err := accountView(ctx, o, id)
	if isMissing(err) && !v.AllRepositories { // no key reaches it, so nothing of it is left
		return wire.GitHubAccountView{ID: id, Running: true}, nil
	}
	return a, err
}

func accountEntry(key string) store.Entry { return store.Entry(config.AccountPath(key)) }

func accountView(ctx context.Context, o *Options, id wire.GitHubID) (wire.GitHubAccountView, error) {
	all, err := accountViews(ctx, o)
	if err != nil {
		return wire.GitHubAccountView{}, err
	}
	i := slices.IndexFunc(all, func(v wire.GitHubAccountView) bool { return v.ID == id })
	if i < 0 {
		return wire.GitHubAccountView{}, missing(accountEntry(config.AccountKey(int64(id))))
	}
	return all[i], nil
}

// accountViews answers each account that a key has reached and each that the settings name.
func accountViews(ctx context.Context, o *Options) ([]wire.GitHubAccountView, error) {
	known, err := o.Store.Overview(ctx)
	if err != nil {
		return nil, err
	}
	keys := map[string]bool{}
	for i := range known.Credentials {
		keys[known.Credentials[i].Key] = true
	}
	private, serves := served(&known)
	at := o.Pool.Snapshot().Revision == known.Settings.Revision
	view := func(id int64) wire.GitHubAccountView {
		key := config.AccountKey(id)
		set, all := known.Settings.Settings.Accounts[key]
		return wire.GitHubAccountView{
			ID: wire.GitHubID(id), Tag: known.Tags[accountEntry(key)], Invalid: unread(&known, accountEntry(key)), Running: at,
			Private: count(private[id]), Served: count(serves[id]),
			Value: wire.GitHubAccountSettings{AllRepositories: all, DefaultProfile: set.DefaultProfile, WriteVariable: set.WriteVariable},
		}
	}
	out := make([]wire.GitHubAccountView, 0, len(known.Accounts))
	for i := range known.Accounts {
		a := &known.Accounts[i]
		v := view(a.ID)
		v.Name, v.Organization, v.RunnerGroups = a.Name, a.Organization, wire.RunnerGroups(a.Groups)
		if keys[a.Credential] {
			v.Connection = wire.ConnectionKey(a.Credential)
		}
		out = append(out, v)
	}
	for key := range known.Settings.Settings.Accounts { // such as those of a file of settings
		id, err := strconv.ParseInt(key[strings.Index(key, ":")+1:], 10, 64)
		if err == nil && !slices.ContainsFunc(out, func(v wire.GitHubAccountView) bool { return v.ID == wire.GitHubID(id) }) {
			out = append(out, view(id))
		}
	}
	return saw(o, listAccounts, out), nil
}

// served counts the private repositories in use of each account, and those that manade
// serves.
func served(o *store.Overview) (private, served map[int64]int) {
	private, served = map[int64]int{}, map[int64]int{}
	for i := range o.Repositories {
		r := &o.Repositories[i]
		if !r.Private || r.Archived {
			continue
		}
		private[r.Account]++
		if _, ok := o.Settings.Settings.Serving(r.ID, r.Account); ok {
			served[r.Account]++
		}
	}
	return private, served
}
