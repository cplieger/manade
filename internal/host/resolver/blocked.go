package resolver

import (
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// blockedMax bounds the names a Blocked holds; past it the one asked for
	// longest ago goes.
	blockedMax  = 200
	blockedKept = 24 * time.Hour
	// UnreadableName stands for every name that is no host name: a job chose
	// its bytes, and a person reads it.
	UnreadableName = "an unreadable name"
)

// Blocked is the names a host without the internet answered as ones that do
// not exist, each with its first and last question. The zero Blocked is
// ready to use.
type Blocked struct {
	names map[string]asked
	mu    sync.Mutex
}

type asked struct{ first, last time.Time }

func (b *Blocked) add(name string, now time.Time) {
	if !readable(name) {
		name = UnreadableName
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.names == nil {
		b.names = map[string]asked{}
	}
	a, held := b.names[name]
	if !held {
		a.first = now
		if len(b.names) >= blockedMax {
			delete(b.names, b.oldest())
		}
	}
	a.last = now
	b.names[name] = a
}

// oldest answers the name asked for longest ago; b.mu is held.
func (b *Blocked) oldest() string {
	var name string
	for n, a := range b.names {
		if name == "" || a.last.Before(b.names[name].last) {
			name = n
		}
	}
	return name
}

// During answers at most limit of the names whose questions overlap from to
// to, in the order they were first asked for.
func (b *Blocked) During(from, to time.Time, limit int) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for n, a := range b.names {
		switch {
		case time.Since(a.last) > blockedKept:
			delete(b.names, n)
		case !a.last.Before(from) && !a.first.After(to):
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(x, y string) int {
		if c := b.names[x].first.Compare(b.names[y].first); c != 0 {
			return c
		}
		return strings.Compare(x, y)
	})
	return out[:min(len(out), limit)]
}

// readable reports a name of letters, digits, hyphens, underscores and dots.
func readable(name string) bool {
	return name != "" && !strings.ContainsFunc(name, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_' && r != '.'
	})
}
