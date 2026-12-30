package appform_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/cplieger/manade/internal/appform"
)

var began = time.Date(2026, 12, 30, 7, 0, 0, 0, time.UTC)

func start(t *testing.T, f *appform.Forms, who, organization string, at time.Time) *appform.Form {
	t.Helper()
	out, err := f.Start(&appform.Asked{
		Who: who, Organization: organization, Name: "manade-home", Homepage: "https://example.org", ReturnTo: "https://manade.example/apps",
		Rights: map[string]string{"metadata": "read"},
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The addresses and the fields are GitHub's:
// https://docs.github.com/en/apps/sharing-github-apps/registering-a-github-app-from-a-manifest#creating-a-github-app-from-a-manifest
func TestAForm(t *testing.T) {
	t.Parallel()
	var forms appform.Forms
	for organization, page := range map[string]string{"": "https://github.com/settings/apps/new", "acme": "https://github.com/organizations/acme/settings/apps/new"} {
		f := start(t, &forms, "alice", organization, began)
		u, err := url.Parse(f.URL)
		if err != nil {
			t.Fatal(err)
		}
		if at := u.Scheme + "://" + u.Host + u.Path; at != page || !reflect.DeepEqual(u.Query(), url.Values{"state": {f.State}}) || len(f.State) < 43 || !f.EndsAt.Equal(began.Add(time.Hour)) {
			t.Errorf("for %q: %s with the state %q until %v; want %s for an hour", organization, f.URL, f.State, f.EndsAt, page)
		}
		var got map[string]any
		if err := json.Unmarshal([]byte(f.Manifest), &got); err != nil {
			t.Fatal(err)
		}
		if want := map[string]any{
			"name": "manade-home", "url": "https://example.org", "redirect_url": "https://manade.example/apps", "public": false,
			"default_permissions": map[string]any{"metadata": "read"},
		}; !reflect.DeepEqual(got, want) {
			t.Errorf("the form says %v, want %v", got, want)
		}
	}
}

func TestAFormCountsOnceForWhoAsked(t *testing.T) {
	t.Parallel()
	var forms appform.Forms
	if _, ok := forms.Take("alice", "", began); ok {
		t.Error("a state that nobody asked for is open")
	}
	f := start(t, &forms, "alice", "acme", began)
	if _, ok := forms.Take("bob", f.State, began); ok {
		t.Error("somebody else took it")
	}
	taken, ok := forms.Take("alice", f.State, began.Add(time.Hour-1))
	if !ok || taken.Organization != "acme" {
		t.Fatalf("for who asked it is open %v, for %q; want acme's", ok, taken.Organization)
	}
	if _, ok := forms.Take("alice", f.State, began); ok {
		t.Error("it was taken twice")
	}
	taken.Back()
	if _, ok := forms.Take("alice", f.State, began.Add(time.Hour)); ok {
		t.Error("it is open after an hour")
	}
	if _, ok := forms.Take("alice", f.State, began); !ok {
		t.Error("given back, it is not open")
	}
}

// Whoever asks again and again takes the oldest forms away and no room.
func TestManyForms(t *testing.T) {
	t.Parallel()
	var forms appform.Forms
	var all []*appform.Form
	for i := range 102 {
		all = append(all, start(t, &forms, fmt.Sprint(i), "", began.Add(time.Duration(i)*time.Second)))
	}
	for i, f := range all {
		if _, ok := forms.Take(fmt.Sprint(i), f.State, began.Add(2*time.Minute)); ok != (i >= 2) {
			t.Errorf("form %d is open %v, want the two oldest gone", i, ok)
		}
	}
}
