package store

import (
	"encoding/binary"
	"time"

	"github.com/cplieger/bolttable/v2"
	"github.com/cplieger/bolttable/v2/ordkey"
	"github.com/cplieger/manade/internal/forge"
)

var _ bolttable.SchemaDescriber = forge.ID{}

// schemaName is recorded in the file at its creation, and an open of a file
// of another schema name is refused.
const schemaName = "manade"

// tables is every table and index this build declares. journal holds one
// row per change to this file's state, keyed in the order written.
type tables struct {
	derived          *bolttable.Table[[]byte, Derived]
	scaleSets        *bolttable.Table[[]byte, ScaleSet]
	routes           *bolttable.Table[[]byte, Route]
	journal          *bolttable.Table[uint64, entry]
	journalCount     *bolttable.Counter[uint64, entry]
	runs             *bolttable.Table[uint64, Run]
	runsByRunner     *bolttable.Index[uint64, Run]
	runsOpen         *bolttable.Index[uint64, Run]
	runsByAge        *bolttable.Index[uint64, Run]
	blobs            *bolttable.Table[uint64, Blob]
	exits            *bolttable.Table[[]byte, Exit]
	hostEvents       *bolttable.Table[uint64, HostEvent]
	hostEventsByHost *bolttable.Index[uint64, HostEvent]
	hostEventsByAge  *bolttable.Index[uint64, HostEvent]
	probes           *bolttable.Table[uint64, Probe]
	probesByHost     *bolttable.Index[uint64, Probe]
	probesByAge      *bolttable.Index[uint64, Probe]
	hostSeen         *bolttable.Table[[]byte, HostSeen]
	poolCA           *bolttable.Table[[]byte, CA]
	joins            *bolttable.Table[[]byte, Join]
	pins             *bolttable.Table[[]byte, Pin]
	bindings         *bolttable.Table[[]byte, Binding]
	bindingsActive   *bolttable.Index[[]byte, Binding]
	leftovers        *bolttable.Table[[]byte, Leftover]
	drainJobs        *bolttable.Table[[]byte, DrainJobs]
}

var schema, declared = declare(bolttable.Must(bolttable.NewSchema(schemaName)))

var (
	derived, scaleSets, routes   = declared.derived, declared.scaleSets, declared.routes
	journal, journalCount        = declared.journal, declared.journalCount
	runs, runsByRunner, runsOpen = declared.runs, declared.runsByRunner, declared.runsOpen
	runsByAge, blobs, exits      = declared.runsByAge, declared.blobs, declared.exits
	hostEvents, hostEventsByHost = declared.hostEvents, declared.hostEventsByHost
	hostEventsByAge, hostSeen    = declared.hostEventsByAge, declared.hostSeen
	probes, probesByHost         = declared.probes, declared.probesByHost
	probesByAge                  = declared.probesByAge
	poolCA, joins, pins          = declared.poolCA, declared.joins, declared.pins
	bindings, bindingsActive     = declared.bindings, declared.bindingsActive
	leftovers, drainJobs         = declared.leftovers, declared.drainJobs
)

// namespace declares the namespace id under its own name.
func namespace(s *bolttable.Schema, id string) *bolttable.Namespace {
	return bolttable.Must(s.Namespace(id, bolttable.NamespaceOptions{ID: id}))
}

// table declares the table name of ns, its declaration ID ns.name.
func table[K, V any](ns *bolttable.Namespace, nsID string, prefix byte, name string, k bolttable.KeyCodec[K], sealed bool) *bolttable.Table[K, V] {
	return bolttable.Must(bolttable.DefineTable(ns, prefix, name, k, bolttable.JSON[V](bolttable.JSONOptions{}),
		bolttable.TableOptions{ID: nsID + "." + name, Sealed: sealed}))
}

// declare declares every namespace of this build in s.
func declare(s *bolttable.Schema) (*bolttable.Schema, *tables) {
	var t tables
	t.derived = table[[]byte, Derived](namespace(s, "meta"), "meta", prefixDerived, "derived", bolttable.BytesKey{}, false)
	gh := namespace(s, "github")
	t.scaleSets = table[[]byte, ScaleSet](gh, "github", prefixScaleSets, "scalesets", bolttable.BytesKey{}, false)
	t.routes = table[[]byte, Route](gh, "github", prefixRoutes, "routes", bolttable.BytesKey{}, false)
	t.journal = table[uint64, entry](namespace(s, "journal"), "journal", prefixJournal, "journal", bolttable.Uint64Key{}, false)
	t.journalCount = bolttable.Must(bolttable.DefineCounter(t.journal, "journal_rows", bolttable.CounterOptions{Revision: "1"},
		func(uint64, *entry) (int64, error) { return 1, nil }))
	hist := namespace(s, "history")
	t.runs = table[uint64, Run](hist, "history", prefixRuns, "runs", bolttable.Uint64Key{}, false)
	t.runsByRunner, t.runsOpen, t.runsByAge = runIndexes(t.runs)
	t.blobs = table[uint64, Blob](hist, "history", prefixBlobs, "runblobs", bolttable.Uint64Key{}, false)
	bolttable.Must(bolttable.DefineCascadePrefix(t.runs, t.blobs, "runblobs_of_run",
		func(id uint64) []byte { return binary.BigEndian.AppendUint64(nil, id) },
		bolttable.CascadeOptions[uint64, uint64, Blob]{Revision: "1", OwnerKey: func(id uint64) (uint64, bool, error) { return id, true, nil }}))
	t.exits = table[[]byte, Exit](hist, "history", prefixExits, "exits", bolttable.BytesKey{}, false)
	t.hostEvents = table[uint64, HostEvent](hist, "history", prefixHostEvents, "hostevents", bolttable.Uint64Key{}, false)
	t.hostEventsByHost, t.hostEventsByAge = timeIndexes(t.hostEvents, "hostevents",
		func(e *HostEvent) string { return e.Host }, func(e *HostEvent) time.Time { return e.At })
	t.probes = table[uint64, Probe](hist, "history", prefixProbes, "probes", bolttable.Uint64Key{}, false)
	t.probesByHost, t.probesByAge = timeIndexes(t.probes, "probes",
		func(p *Probe) string { return p.Host }, func(p *Probe) time.Time { return p.At })
	t.hostSeen = table[[]byte, HostSeen](hist, "history", prefixHostSeen, "hostseen", bolttable.BytesKey{}, false)
	en := namespace(s, "enrol")
	t.poolCA = table[[]byte, CA](en, "enrol", prefixCA, "ca", bolttable.BytesKey{}, true)
	t.joins = table[[]byte, Join](en, "enrol", prefixJoins, "joins", bolttable.BytesKey{}, false)
	t.pins = table[[]byte, Pin](en, "enrol", prefixPins, "pins", bolttable.BytesKey{}, false)
	re := namespace(s, "realise")
	t.bindings = table[[]byte, Binding](re, "realise", prefixBindings, "bindings", bolttable.BytesKey{}, false)
	t.bindingsActive = bolttable.Must(bolttable.DefineIndex(t.bindings, "bindings_active", bolttable.IndexOptions{Unique: true, Revision: "1"},
		func(_ []byte, b *Binding) ([]bolttable.Entry, error) {
			if b.State != StateActive {
				return nil, nil
			}
			return []bolttable.Entry{{Key: b.key()}}, nil
		}))
	t.leftovers = table[[]byte, Leftover](re, "realise", prefixLeftovers, "leftovers", bolttable.BytesKey{}, false)
	t.drainJobs = table[[]byte, DrainJobs](re, "realise", prefixDrainJobs, "drain_jobs", bolttable.BytesKey{}, false)
	return s, &t
}

// ageKey orders t as a time-ordered key.
func ageKey(t time.Time) []byte { return ordkey.AppendTime(nil, t) }
