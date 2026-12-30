package api

import (
	"context"
	"errors"
	"strings"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/storewire"
	"github.com/cplieger/go/storewire/settingsapi"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/pool"
	"github.com/cplieger/manade/internal/store"
)

// Machines, kinds of job and repositories are each an entry of the settings, saved by
// itself under its own tag.

// Pool is what runs the jobs.
type Pool interface {
	Snapshot() pool.Snapshot
	// Running gives it the settings as they are now, and reports whether it runs by them
	// after a moment.
	Running(ctx context.Context) bool
	// Stop ends the job of a runner, and reports whether it runs one and whether nobody
	// had asked before. StopWaitedFor ends those that a change of a host's settings waits
	// for, and StopLeaving those of a repository on the profiles that it leaves; each
	// answers how many nobody had ended before. Check has a host checked again.
	Stop(runner string) (runs, first bool)
	StopWaitedFor(host string) int
	StopLeaving(repository string) int
	Check(host string) bool
	// TakeOver has it work with a scale set or a runner group it did not make, false where
	// that one is not in the way. PullImage has the hosts of a profile look for a newer
	// image, and answers how many do.
	TakeOver(scope string, name *pool.TakenName, record func(id int, group int64) error) (bool, error)
	PullImage(ctx context.Context, profile string) int
}

func entryOwners() []*httpwire.Owner {
	return []*httpwire.Owner{storewire.Owner(), settingsapi.Owner()}
}

// saves are the codes of a call that saves an entry.
func saves(more ...errcode.Code) []errcode.Code {
	return append(append([]errcode.Code{httpwire.CodeInvalidBody}, store.Codes()...), more...)
}

// saveEntry saves what do makes of the settings, and has the pool run by them.
func saveEntry(ctx context.Context, o *Options, e *store.EntryEdit, do func(*config.Settings) error) error {
	if err := putEntry(ctx, o, e, do); err != nil {
		return err
	}
	o.Pool.Running(ctx)
	return nil
}

// putEntry is saveEntry without the wait for the pool.
func putEntry(ctx context.Context, o *Options, e *store.EntryEdit, do func(*config.Settings) error) error {
	e.By, e.Attempt = *actor(ctx), httpwire.Attempt(ctx)
	if err := o.Store.EditEntry(ctx, e, do); err != nil {
		return refused(err, e.Entry)
	}
	return nil
}

// refused is err for a call over the entry at, whose settings its body holds as value.
func refused(err error, at store.Entry) error {
	if errors.Is(err, store.ErrNoEntry) {
		return missing(at)
	}
	bad, ok := errors.AsType[errcode.FieldErrors](err)
	if !ok {
		return err
	}
	out := &httpwire.Error{Code: httpwire.CodeInvalidBody, Message: "the settings break a rule", Fields: make([]errcode.Field, len(bad))}
	for i, f := range bad {
		if in, ok := strings.CutPrefix(f.Path, string(at)); ok {
			f.Path = "value" + in
		}
		out.Fields[i] = f
	}
	return out
}

// missing says that the settings have no entry at.
func missing(at store.Entry) error {
	switch section, _, _ := strings.Cut(string(at), "["); section {
	case "hosts":
		return &httpwire.Error{Code: codes.HostNotFound, Message: "there is no machine of this name"}
	case "profiles":
		return &httpwire.Error{Code: codes.ProfileNotFound, Message: "there is no kind of job of this name"}
	case "accounts":
		return &httpwire.Error{Code: codes.AccountNotFound, Message: "there is no account of this number"}
	}
	return &httpwire.Error{Code: codes.RepositoryNotFound, Message: "there is no repository of this number"}
}

// unread are the fields of the entry at that this version could not read, by their
// place in it.
func unread(o *store.Overview, at store.Entry) (paths []string) {
	for i := range o.Settings.Lost {
		if in, ok := strings.CutPrefix(o.Settings.Lost[i].Path, string(at)); ok {
			paths = append(paths, strings.TrimPrefix(in, "."))
		}
	}
	return paths
}
