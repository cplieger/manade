// Package appform makes a GitHub App through GitHub's own form
// (https://docs.github.com/en/apps/sharing-github-apps/registering-a-github-app-from-a-manifest):
// a browser sends the text of the form to GitHub, a person presses a button there, and
// GitHub sends the browser back with a code that stands for the App's key.
package appform

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"sync"
	"time"
)

// lasts is how long GitHub's form counts, from sending it to turning the code in.
const lasts = time.Hour

// most is how many forms can be open together. The oldest one ends for a new one.
const most = 100

// Asked is what somebody wants an App for.
type Asked struct {
	// Who is who asks. Nobody else can end the form here. At GitHub the code alone is
	// enough, whoever has it.
	Who string
	// Organization is who is to own the App, "" for the account that the browser is
	// signed in to at GitHub.
	Organization string
	Name         string
	// Homepage is the page that GitHub shows with the App, and ReturnTo where it sends
	// the browser with the code and the state.
	Homepage, ReturnTo string
	// Rights are the permissions that the App asks for, by GitHub's names.
	Rights map[string]string
}

// Form is what a browser sends to GitHub, as a POST of a form to URL with Manifest in its
// field "manifest".
type Form struct {
	EndsAt        time.Time
	URL, Manifest string
	// State comes back with the code. It says that this form was asked for here.
	State string
}

// Forms are the open ones. They are kept in memory alone, so none outlives a restart. The
// zero value has none.
type Forms struct {
	open map[[sha256.Size]byte]form
	mu   sync.Mutex
}

type form struct {
	ends              time.Time
	who, organization string
}

// Start opens a form.
func (f *Forms) Start(a *Asked, now time.Time) (*Form, error) {
	text, err := json.Marshal(map[string]any{
		"name": a.Name, "url": a.Homepage, "redirect_url": a.ReturnTo, "public": false, "default_permissions": a.Rights,
	})
	if err != nil {
		return nil, err
	}
	raw := make([]byte, 32)
	_, _ = rand.Read(raw) // never fails
	out := &Form{EndsAt: now.Add(lasts), Manifest: string(text), State: base64.RawURLEncoding.EncodeToString(raw)}
	to := url.URL{Scheme: "https", Host: "github.com", Path: Page(a.Organization) + "/new", RawQuery: url.Values{"state": {out.State}}.Encode()}
	out.URL = to.String()

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.open == nil {
		f.open = map[[sha256.Size]byte]form{}
	}
	for key, o := range f.open {
		if !now.Before(o.ends) {
			delete(f.open, key)
		}
	}
	for len(f.open) >= most {
		var oldest [sha256.Size]byte
		for key, o := range f.open {
			if first, ok := f.open[oldest]; !ok || o.ends.Before(first.ends) {
				oldest = key
			}
		}
		delete(f.open, oldest)
	}
	f.open[sha256.Sum256([]byte(out.State))] = form{who: a.Who, organization: a.Organization, ends: out.EndsAt}
	return out, nil
}

// Taken is a form that Take has closed.
type Taken struct {
	// Organization is who was to own the App.
	Organization string
	// Back opens it again, for a code that was not turned in.
	Back func()
}

// Take closes the form of state for who and reports whether it was open, so that nobody
// turns one code in twice at the same time.
func (f *Forms) Take(who, state string, now time.Time) (t Taken, ok bool) {
	key := sha256.Sum256([]byte(state))
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.open[key]
	if !ok || o.who != who || !now.Before(o.ends) {
		return Taken{}, false
	}
	delete(f.open, key)
	return Taken{Organization: o.organization, Back: func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.open[key] = o
	}}, true
}

// Page is where GitHub lists the Apps that organization owns, or the person who looks,
// as a path at github.com.
func Page(organization string) string {
	if organization == "" {
		return "/settings/apps"
	}
	return "/organizations/" + url.PathEscape(organization) + "/settings/apps"
}
