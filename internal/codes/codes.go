// Package codes holds manade's one error catalog: every code a manade
// listener answers, with its status and remediation.
package codes

import (
	"net/http"
	"reflect"

	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sse/v3"
	"github.com/cplieger/manade/internal/wire"
)

// The host channel's codes.
const (
	// HostVersionMismatch is the upgrade refusal of a peer speaking another
	// wire version; httpwire owns upgrade_required as a 400.
	HostVersionMismatch errcode.Code = "host_version_mismatch"
	CertificateRequired errcode.Code = "certificate_required"
	NameMismatch        errcode.Code = "name_mismatch"
	HostNameInUse       errcode.Code = "host_name_in_use"
	Unavailable         errcode.Code = "unavailable"
)

// The enrolment's codes.
const (
	TokenUnknown     errcode.Code = "token_unknown"
	TokenExpired     errcode.Code = "token_expired"
	TokenUsed        errcode.Code = "token_used"
	NameHeld         errcode.Code = "name_held"
	RequestSignature errcode.Code = "request_signature"
)

// The admin socket's codes.
const (
	JoinTokenRefused    errcode.Code = "join_token_refused" //nolint:gosec // G101: an error code, not a credential
	HostAddressUnusable errcode.Code = "host_address_unusable"
	HostListenerDown    errcode.Code = "host_listener_down"
)

// The host API's codes.
const (
	UnknownProfile    errcode.Code = "unknown_profile"
	ProfileRefused    errcode.Code = "profile_refused"
	NotReady          errcode.Code = "not_ready"
	UnknownRunner     errcode.Code = "unknown_runner"
	ProbeTimeout      errcode.Code = "probe_timeout"
	ProbeCancelled    errcode.Code = "probe_cancelled"
	SectionRefused    errcode.Code = "section_refused"
	WaitingForSection errcode.Code = "waiting_for_section"
	Starting          errcode.Code = "starting"
	Applying          errcode.Code = "applying"
)

// The product API's codes.
const (
	// AccountNotReached is an account at GitHub that a key does not reach.
	AccountNotReached errcode.Code = "account_not_reached"
)

// StreamingUnsupported is sse's code for a response writer that cannot stream.
const StreamingUnsupported errcode.Code = "streaming_unsupported"

const rejoin = "Give the host a new join token."

// The six codes without NoEffect answer a failed enrolment, which counts
// against its sender (internal/enrol).
var own = map[errcode.Code]httpwire.Spec{
	AccountNotReached:   {Status: http.StatusConflict, Detail: reflect.TypeFor[wire.NotReached](), Remediation: "Where detail has a problem, GitHub refuses the key there, so repair that first. Else choose an account that the key lists in also_reaches.", NoEffect: true},
	HostVersionMismatch: {Status: http.StatusUpgradeRequired, Remediation: "Update the host or the control plane, whichever is behind.", NoEffect: true},
	CertificateRequired: {Status: http.StatusForbidden, Remediation: "Enrol the host with a join token first; only an enrolled host's certificate reaches this route.", NoEffect: true},
	NameMismatch:        {Status: http.StatusForbidden, Remediation: "Run the host under the name its certificate or join token was made for."},
	HostNameInUse:       {Status: http.StatusConflict, Remediation: "Give this host another name, or remove the host or the join that holds the name.", NoEffect: true},
	Unavailable:         {Status: http.StatusServiceUnavailable, Remediation: "Retry; the host retries on its own.", NoEffect: true},
	TokenUnknown:        {Status: http.StatusForbidden, Remediation: rejoin},
	TokenExpired:        {Status: http.StatusForbidden, Remediation: rejoin},
	TokenUsed:           {Status: http.StatusForbidden, Remediation: rejoin},
	NameHeld:            {Status: http.StatusForbidden, Remediation: "Press Join again on the enrolled host first, then give this host a new join token."},
	RequestSignature:    {Status: http.StatusBadRequest, Remediation: "Send a certificate request signed by the key it names."},
	UnknownProfile:      {Status: http.StatusNotFound, Remediation: "Deliver a section that defines the profile before starting a runner of it.", NoEffect: true},
	ProfileRefused:      {Status: http.StatusForbidden, Remediation: "List this host in the profile, or start the runner on a host the profile lists.", NoEffect: true},
	NotReady:            {Status: http.StatusConflict, Remediation: "Retry once the host reports the profile ready; the reason says what it waits for.", NoEffect: true},
	UnknownRunner:       {Status: http.StatusNotFound, Remediation: "List the host's runners and name one it holds.", NoEffect: true},
	ProbeTimeout:        {Status: http.StatusGatewayTimeout, Remediation: "Run the probe again.", NoEffect: true},
	ProbeCancelled:      {Status: http.StatusConflict, Remediation: "Run the probe again under the host's current policy.", NoEffect: true},
	SectionRefused:      {Status: http.StatusUnprocessableEntity, Remediation: "Fix each field the refusal names, then deliver the section again.", NoEffect: true},
	WaitingForSection:   {Status: http.StatusServiceUnavailable, Remediation: "Deliver the host its section first.", NoEffect: true},
	Starting:            {Status: http.StatusServiceUnavailable, Remediation: "Retry once the host has brought its section up.", NoEffect: true},
	Applying:            {Status: http.StatusServiceUnavailable, Remediation: "Deliver the section again once the host has applied the one before.", NoEffect: true},
	JoinTokenRefused:    {Status: http.StatusUnprocessableEntity, Remediation: "Fix each field the refusal names, then ask for the join token again.", NoEffect: true},
	HostAddressUnusable: {Status: http.StatusConflict, Remediation: "Set installation.host_address as the message says, then ask for the join token again.", NoEffect: true},
	HostListenerDown:    {Status: http.StatusConflict, Remediation: "Bring the host listener up as the message says, then ask for the join token again.", NoEffect: true},
}

// Catalog is the catalog every manade listener writes its errors through.
var Catalog = build()

func build() *httpwire.Catalog {
	c, err := httpwire.NewCatalog(httpwire.PlainSpecs(sse.CodeSpecs()), accesswire.Specs(), accesswire.RouteSpecs(), rules(), own)
	if err != nil {
		panic(err)
	}
	return c
}
