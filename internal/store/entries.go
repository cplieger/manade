package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cplieger/go/sqlitestore"
	library "github.com/cplieger/go/sqlitestore/settings"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/serving"
)

// Entry names one host, profile, repository or account: the path of its entry in the settings,
// "hosts[nas]", as config.HostPath and its like write it. Each is saved by itself, under a tag of its own.
type Entry string

// ErrNoEntry says that there is no such host, profile, repository or account.
var ErrNoEntry = errors.New("store: there is no such entry")

// EntryEdit is one save of an entry.
type EntryEdit struct {
	Entry Entry
	// Tag is the one the entry was read with, "" for one that is new. Attempt is equal
	// for two sendings of one save and for nothing else.
	Tag, Attempt string
	By           Actor
	// Whole says that somebody saves all of the entry: what this version could not read
	// of it counts as chosen from then on.
	Whole bool
}

// EditEntry is Edit for one entry, which do puts into the settings, changes or takes out.
// Its error is ErrNoEntry where the entry is gone, and the library's ErrStale where
// somebody has changed it since its tag was read. A save that comes a second time
// changes nothing.
func (s *Store) EditEntry(ctx context.Context, e *EntryEdit, do func(*config.Settings) error) error {
	return s.save(ctx, func(t tx) error {
		if e.Tag != "" {
			now, found, err := tagAt(t, e.Entry)
			switch {
			case err != nil:
				return err
			case !found:
				return ErrNoEntry
			case now.tag == e.Tag:
			case e.Attempt != "" && now.was == e.Tag && now.mark == e.Attempt:
				return nil
			default:
				return library.ErrStale
			}
		}
		var whole []string
		if e.Whole {
			whole = []string{string(e.Entry)}
		}
		if err := s.edit(t, &e.By, string(e.Entry), whole, do); err != nil {
			return err
		}
		return newTag(t, e.Entry, e.Tag, e.Attempt)
	})
}

func tagAt(t tx, at Entry) (tagRow, bool, error) {
	return sqlitestore.One(t.ctx, t, func(rows *sql.Rows) (r tagRow, err error) {
		err = rows.Scan(&r.tag, &r.was, &r.mark)
		return r, err
	}, `select tag, was, mark from entries where path = ?`, at)
}

// newTag gives the entry at a tag of its own after a save, one that changed nothing too.
func newTag(t tx, at Entry, was, mark string) error {
	return t.exec(`update entries set tag = ?, was = ?, mark = ? where path = ?`, rand.Text(), was, mark, at)
}

// EntryTag is an entry, and the tag it was read with.
type EntryTag struct {
	Entry Entry
	Tag   string
}

// EntriesError names the rows of an EditEntries that it could not save, from 0: those that
// somebody has changed since, and those that are gone.
type EntriesError struct{ Stale, Gone []int }

func (e *EntriesError) Error() string {
	return fmt.Sprintf("store: %d entries were changed since and %d are gone", len(e.Stale), len(e.Gone))
}

// EditEntries is EditEntry for several of one section, which do changes together: all of
// them are saved, or none. The rules judge what they are together.
func (s *Store) EditEntries(ctx context.Context, by *Actor, rows []EntryTag, do func(*config.Settings) error) error {
	return s.save(ctx, func(t tx) error {
		var bad EntriesError
		whole := make([]string, len(rows))
		for i, r := range rows {
			now, found, err := tagAt(t, r.Entry)
			switch {
			case err != nil:
				return err
			case !found:
				bad.Gone = append(bad.Gone, i)
			case now.tag != r.Tag:
				bad.Stale = append(bad.Stale, i)
			}
			whole[i] = string(r.Entry)
		}
		if len(bad.Stale)+len(bad.Gone) > 0 {
			return &bad
		}
		if err := s.edit(t, by, "", whole, do); err != nil {
			return err
		}
		for _, r := range rows {
			if err := newTag(t, r.Entry, r.Tag, ""); err != nil {
				return err
			}
		}
		return nil
	})
}

func in[T any](all map[string]T, key string) bool {
	_, ok := all[key]
	return ok
}

// tagRow is an entry's tag, the one before, and the mark of the save between them.
type tagRow struct{ tag, was, mark string }

// Overview is what a person sees of the hosts, profiles, repositories and accounts.
type Overview struct {
	// Tags are of the entries of the settings, Pins of the hosts that have joined, and
	// Joins are the ends of the join codes that nobody has used, by host.
	Tags  map[Entry]string
	Pins  map[string]Pin
	Joins map[string]time.Time
	// Limits are what the start file of each host lets the settings give its jobs, of
	// those that have said so and that no other computer is about to replace.
	Limits map[string]*config.Ceiling
	GitHub
}

// Overview answers all of it from one read.
func (s *Store) Overview(ctx context.Context) (o Overview, err error) {
	err = s.read(ctx, func(t tx) error {
		if o.GitHub, err = s.gitHub(t); err != nil {
			return err
		}
		if o.Tags, err = tags(t); err != nil {
			return err
		}
		if o.Pins, err = pins(t); err != nil {
			return err
		}
		if o.Joins, err = joins(t, now()); err != nil {
			return err
		}
		o.Limits, err = ceilings(t.ctx, t, now())
		return err
	})
	return o, err
}

func tags(t tx) (map[Entry]string, error) { return texts(t, `select path, tag from entries`) }

// texts answers the rows of query, a text by entry.
func texts(t tx, query string) (map[Entry]string, error) {
	type row struct {
		path Entry
		text string
	}
	all, err := sqlitestore.All(t.ctx, t, func(rows *sql.Rows) (r row, err error) {
		err = rows.Scan(&r.path, &r.text)
		return r, err
	}, query)
	out := make(map[Entry]string, len(all))
	for _, r := range all {
		out[r.path] = r.text
	}
	return out, err
}

func entries(set *config.Settings, known []serving.Repository, owners []Account) []Entry {
	var all []Entry
	for name := range set.Hosts {
		all = append(all, Entry(config.HostPath(name)))
	}
	for name := range set.Profiles {
		all = append(all, Entry(config.ProfilePath(name)))
	}
	for key := range set.Repositories {
		all = append(all, Entry(config.RepositoryPath(key)))
	}
	for i := range known { // one that nobody has chosen is an entry too
		if key := config.RepositoryKey(known[i].ID); !in(set.Repositories, key) {
			all = append(all, Entry(config.RepositoryPath(key)))
		}
	}
	for key := range set.Accounts {
		all = append(all, Entry(config.AccountPath(key)))
	}
	for i := range owners {
		if key := config.AccountKey(owners[i].ID); !in(set.Accounts, key) {
			all = append(all, Entry(config.AccountPath(key)))
		}
	}
	return all
}

// tagEntries gives a new tag to each entry of set, each repository of known and each
// account of owners that has none, or of which one of the fields at changed is new, and
// takes those of what is gone. The tags are drawn, so none comes twice, also not after a
// restore, which brings none back.
func tagEntries(t tx, set *config.Settings, known []serving.Repository, owners []Account, changed []string) error {
	have, err := tags(t)
	if err != nil {
		return err
	}
	for _, e := range entries(set, known, owners) {
		_, had := have[e]
		delete(have, e)
		if had && !slices.ContainsFunc(changed, func(path string) bool {
			return strings.HasPrefix(path, string(e)) || strings.HasPrefix(string(e), path+"[")
		}) {
			continue
		}
		if err := t.exec(`insert into entries(path, born, tag, was, mark) values(?, ?, ?, '', '')
			on conflict(path) do update set tag = excluded.tag, was = '', mark = ''`, e, rand.Text(), rand.Text()); err != nil {
			return err
		}
	}
	for e := range have {
		if err := t.exec(`delete from entries where path = ?`, e); err != nil {
			return err
		}
	}
	return nil
}
