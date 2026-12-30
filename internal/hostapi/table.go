package hostapi

import (
	_ "embed"
	"errors"
	"net/http"
	"reflect"

	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/codes"
)

// Document is the host table's OpenAPI document, which cmd/wiregen writes
// from Table.
//
//go:embed openapi.gen.json
var Document []byte

// channel admits every row: the link the host opened is admitted by its
// listener before any row runs, so no row carries a scheme of its own.
var channel = httpwire.Access{Class: httpwire.Public}

const byListener = " The request is authenticated by the listener that admitted the host's link."

// runnerParams is a runner row's path.
type runnerParams struct {
	Name runnerName `json:"name"`
}

// runnerName is a runner's container name.
type runnerName string

// Bytes bounds a runner name from one byte to the longest one the control
// plane registers.
func (runnerName) Bytes() (lo, hi int) { return 1, 64 }

// UnmarshalText refuses a name runnerNameRe does not match, so the binder
// answers invalid_path before a handler reads the name.
func (n *runnerName) UnmarshalText(b []byte) error {
	if !runnerNameRe.Match(b) {
		return errNotARunnerName
	}
	*n = runnerName(b)
	return nil
}

var errNotARunnerName = errors.New("not a runner name")

// deleteQuery is a runners.delete query.
type deleteQuery struct {
	// Diag asks for the runner's _diag tar before the removal.
	Diag bool `json:"diag,omitempty"`
}

// logsQuery is a runners.logs query.
type logsQuery struct {
	Tail *logTail `json:"tail,omitempty"`
}

// logTail is a log tail's line count.
type logTail int64

// Range bounds a tail.
func (logTail) Range() (lo, hi int64) { return 1, logTailMax }

var upCodes = []errcode.Code{codes.WaitingForSection, codes.Starting}

func withUp(cs ...errcode.Code) []errcode.Code {
	return append(append([]errcode.Code{}, upCodes...), cs...)
}

// Table answers the host API's table. It has no prefix because the host's
// Link serves this table alone; its version travels in the upgrade request.
func Table() *httpwire.Table {
	runner := reflect.TypeFor[runnerParams]()
	return &httpwire.Table{
		Version: Version,
		Catalog: codes.Catalog,
		MaxBody: SectionLimit,
		Areas: []httpwire.Area{
			{Name: "status", Description: "The host's link, section, limits, profiles and checks."},
			{Name: "runners", Description: "The runners the host holds: their containers, records, logs and diagnostics."},
			{Name: "events", Description: "The stream of runner changes the host sends while its link is open."},
			{Name: "probe", Description: "The egress probe, which checks what the host's jobs can reach."},
			{Name: "images", Description: "The images of the profiles."},
			{Name: "section", Description: "The host's section of the control plane's settings, which the host checks, writes and applies."},
		},
		Endpoints: []httpwire.Endpoint{
			{
				Name: "status.get", Method: http.MethodGet, Path: "/status", Access: channel,
				Summary: "Read the host's status", Description: "Answers the host's link, section, limits, profiles and checks." + byListener,
				Response: reflect.TypeFor[Status](),
			},
			{
				Name: "runners.launch", Method: http.MethodPost, Path: "/runners/launch", Access: channel, MaxBody: requestLimit,
				Summary: "Launch a runner", Description: "Records the runner and answers at once; a runner the host already holds answers its record." + byListener,
				Request: reflect.TypeFor[RunnerRequest](), Response: reflect.TypeFor[RunnerAnswer](),
				Codes:   withUp(codes.UnknownProfile, codes.ProfileRefused, codes.NotReady, httpwire.CodeInvalidBody),
				Reasons: map[errcode.Code]httpwire.ReasonSet{codes.NotReady: {Listed: Reason("").Values(), Open: true}},
			},
			{
				Name: "runners.all", Method: http.MethodGet, Path: "/runners/all", Access: channel,
				Summary: "List the runners", Description: "Answers every runner the host holds." + byListener,
				Response: reflect.TypeFor[RunnerList](), Codes: withUp(),
			},
			{
				Name: "runners.delete", Method: http.MethodDelete, Path: "/runners/{name}", Access: channel,
				Summary:     "Remove a runner",
				Description: "Stops and removes the runner's container and its record; with `diag`, answers its `_diag` tar first, or 204 when it has none." + byListener,
				Kind:        httpwire.Raw, ContentTypes: []string{"application/x-tar"},
				Successes: []httpwire.Success{{Status: http.StatusNoContent}},
				Params:    runner, Query: reflect.TypeFor[deleteQuery](), Codes: withUp(),
			},
			{
				Name: "runners.logs", Method: http.MethodGet, Path: "/runners/{name}/logs", Access: channel,
				Summary: "Read a runner's log", Description: "Answers the runner's last tail lines." + byListener,
				Kind: httpwire.Raw, ContentTypes: []string{"text/plain"},
				Params: runner, Query: reflect.TypeFor[logsQuery](), Codes: withUp(codes.UnknownRunner),
			},
			{
				Name: "events.stream", Method: http.MethodGet, Path: "/events", Access: channel,
				Summary:     "Stream runner changes",
				Description: "Streams each runner change and a heartbeat while none changes; restarting is the last event before the host restarts." + byListener,
				Kind:        httpwire.Stream, Codes: withUp(codes.StreamingUnsupported),
				Events: []httpwire.Event{
					{Name: string(eventHeartbeat), Data: reflect.TypeFor[Event]()},
					{Name: string(EventRunner), Data: reflect.TypeFor[Event]()},
					{Name: string(EventRestarting), Data: reflect.TypeFor[Event]()},
				},
			},
			{
				Name: "probe.run", Method: http.MethodPost, Path: "/probe/run", Access: channel,
				Summary: "Run the egress probe", Description: "Runs the egress probe after any run in progress ends." + byListener,
				Response: reflect.TypeFor[ProbeReport](), Codes: withUp(codes.ProbeTimeout, codes.ProbeCancelled),
			},
			{
				Name: "images.pull", Method: http.MethodPost, Path: "/images/pull", Access: channel, MaxBody: requestLimit,
				Summary: "Look for a newer image", Description: "Has the host ask the registry for the profile's image now, and pull one that is newer. It answers at once, and the profile's status says when the check has ended." + byListener,
				Request: reflect.TypeFor[imagePull](), Codes: withUp(codes.UnknownProfile, httpwire.CodeInvalidBody),
			},
			{
				Name: "section.deliver", Method: http.MethodPost, Path: "/section/deliver", Access: channel,
				Summary: "Deliver the host's section", Description: "Checks the section, writes it and applies it, answering how." + byListener,
				Request: reflect.TypeFor[Section](), Response: reflect.TypeFor[SectionAnswer](),
				Codes: withUp(codes.Applying, codes.SectionRefused, httpwire.CodeInvalidBody),
			},
		},
	}
}
