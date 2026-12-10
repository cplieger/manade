// Package codes holds manade's one error catalog: every code a manade
// listener answers, with its status and remediation.
package codes

import (
	"net/http"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpserver/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sse/v3"
)

// The host channel's codes.
const (
	// HostVersionMismatch is the upgrade refusal of a peer speaking another
	// wire version; httpwire owns upgrade_required as a 400.
	HostVersionMismatch httpserver.ErrorCode = "host_version_mismatch"
	CertificateRequired httpserver.ErrorCode = "certificate_required"
	NameMismatch        httpserver.ErrorCode = "name_mismatch"
	HostNameInUse       httpserver.ErrorCode = "host_name_in_use"
	Unavailable         httpserver.ErrorCode = "unavailable"
)

// The enrolment's codes.
const (
	TokenUnknown     httpserver.ErrorCode = "token_unknown"
	TokenExpired     httpserver.ErrorCode = "token_expired"
	TokenUsed        httpserver.ErrorCode = "token_used"
	NameHeld         httpserver.ErrorCode = "name_held"
	RequestSignature httpserver.ErrorCode = "request_signature"
)

// The admin socket's codes.
const (
	JoinTokenRefused httpserver.ErrorCode = "join_token_refused" //nolint:gosec // G101: an error code, not a credential
)

// The host API's codes.
const (
	UnknownProfile    httpserver.ErrorCode = "unknown_profile"
	ProfileRefused    httpserver.ErrorCode = "profile_refused"
	NotReady          httpserver.ErrorCode = "not_ready"
	UnknownRunner     httpserver.ErrorCode = "unknown_runner"
	ProbeTimeout      httpserver.ErrorCode = "probe_timeout"
	ProbeCancelled    httpserver.ErrorCode = "probe_cancelled"
	SectionRefused    httpserver.ErrorCode = "section_refused"
	WaitingForSection httpserver.ErrorCode = "waiting_for_section"
	Starting          httpserver.ErrorCode = "starting"
	Applying          httpserver.ErrorCode = "applying"
)

// StreamingUnsupported is sse's refusal of a writer that cannot stream,
// which the host's events stream answers itself.
const StreamingUnsupported httpserver.ErrorCode = "streaming_unsupported"

const rejoin = "Give the host a new join token."

var own = map[httpserver.ErrorCode]httpserver.CodeSpec{
	HostVersionMismatch: {Status: http.StatusUpgradeRequired, Remediation: "Run the host and the control plane from the same manade release.", NoEffect: true},
	CertificateRequired: {Status: http.StatusForbidden, Remediation: "Enrol the host with a join token first; only an enrolled host's certificate reaches this route.", NoEffect: true},
	NameMismatch:        {Status: http.StatusForbidden, Remediation: "Run the host under the name its certificate or join token was made for.", NoEffect: true},
	HostNameInUse:       {Status: http.StatusConflict, Remediation: "Give this host another name, or remove the host or the join that holds the name.", NoEffect: true},
	Unavailable:         {Status: http.StatusServiceUnavailable, Remediation: "Retry; the host retries on its own.", NoEffect: true},
	TokenUnknown:        {Status: http.StatusForbidden, Remediation: rejoin, NoEffect: true},
	TokenExpired:        {Status: http.StatusForbidden, Remediation: rejoin, NoEffect: true},
	TokenUsed:           {Status: http.StatusForbidden, Remediation: rejoin, NoEffect: true},
	NameHeld:            {Status: http.StatusForbidden, Remediation: "Press Join again on the enrolled host first, then give this host a new join token.", NoEffect: true},
	RequestSignature:    {Status: http.StatusBadRequest, Remediation: "Send a certificate request signed by the key it names.", NoEffect: true},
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
}

// Catalog is the catalog every manade listener writes its errors through.
var Catalog = build()

func build() *httpwire.Catalog {
	c := httpwire.NewCatalog()
	if err := c.AddOwned(own); err != nil {
		panic(err)
	}
	stream := sse.CodeSpecs()[errcode.Code(StreamingUnsupported)]
	if err := c.Add(StreamingUnsupported, httpserver.CodeSpec(stream)); err != nil {
		panic(err)
	}
	return c
}
