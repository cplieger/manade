// Package codes holds manade's one error catalog: every code a manade
// listener answers, with its status and remediation.
package codes

import (
	"net/http"

	"github.com/cplieger/go/httpserver/v2"
	"github.com/cplieger/go/httpwire"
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
}

// Catalog is the catalog every manade listener writes its errors through.
var Catalog = build()

func build() *httpwire.Catalog {
	c := httpwire.NewCatalog()
	if err := c.AddOwned(own); err != nil {
		panic(err)
	}
	return c
}
