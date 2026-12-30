// Package hostlink is the channel between the control plane and its hosts:
// a host dials the control plane, upgrades one HTTP/1.1 request, and then
// serves the host API over HTTP/2 on that connection while the control
// plane calls it.
package hostlink

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/cplieger/go/core/textsafe"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/codes"
	"github.com/cplieger/manade/internal/config"
	"github.com/cplieger/manade/internal/hostapi"
)

// protocol is the upgrade token: the host API and the first number of its
// version, which both sides must have alike.
var protocol = protocolPrefix + strconv.Itoa(hostapi.Version.Major)

const protocolPrefix = "manade-host/"

// The routes a host calls before its upgrade: the upgrade itself, and over
// TLS its enrolment and its renewal.
const (
	connectPath = "/connect"
	EnrolPath   = "/enrol"
	RenewPath   = "/renew"
)

// ControlPlaneName is the DNS name of the control plane's host-channel
// certificate, which a host checks whatever address it dials and which no
// host may take.
const ControlPlaneName = "manade-control-plane"

// The headers of the upgrade request.
const (
	headerName     = "Manade-Host"
	headerAPI      = "Manade-Api"
	headerBuild    = "Manade-Build"
	headerInstance = "Manade-Instance"
	headerSection  = "Manade-Section"
)

// pingTimeout is both sides' HTTP/2 SendPingTimeout and PingTimeout: a peer
// that stops answering is dropped 20 seconds after its last frame.
const pingTimeout = 10 * time.Second

// handshakeTimeout bounds a dial and the upgrade's request and answer.
const handshakeTimeout = 10 * time.Second

// refusalLimit caps a refusal's body as either side reads it.
const refusalLimit = 4 << 10

// Hello is what a host says about itself in its upgrade request.
type Hello struct {
	// Name is the host's name, MANADE_HOST.
	Name string
	// Build is the host's build version.
	Build string
	// Instance identifies one run of the host.
	Instance string
	// Section is the revision of the section the host last applied, empty
	// before its first.
	Section string
}

func (h *Hello) header(hd http.Header) {
	hd.Set(headerName, h.Name)
	hd.Set(headerBuild, h.Build)
	hd.Set(headerInstance, h.Instance)
	if h.Section != "" {
		hd.Set(headerSection, h.Section)
	}
}

// helloFrom reads a host's Hello, refusing a name no host may have.
func helloFrom(hd http.Header) (Hello, error) {
	h := Hello{
		Name: hd.Get(headerName), Build: hd.Get(headerBuild),
		Instance: hd.Get(headerInstance), Section: hd.Get(headerSection),
	}
	if !config.IsHostName(h.Name) {
		return Hello{}, errors.New(headerName + ": want a lowercase DNS label")
	}
	return h, nil
}

// versionRefusal is the 426's body: its own shape, since a host of another
// wire version reads it, with the envelope's code, message and remediation.
type versionRefusal struct {
	Code        string `json:"code"`
	Message     string `json:"message"`
	Remediation string `json:"remediation"`
	// Want is the protocol the control plane speaks.
	Want string `json:"want"`
	// Got is the protocol the host asked for.
	Got string `json:"got"`
}

// NameInUse is the refusal of a socket host naming a host enrolled on
// another machine or a pending join.
func NameInUse(text string) *httpwire.Error {
	return &httpwire.Error{Code: codes.HostNameInUse, Message: text}
}

func writeVersionRefusal(w http.ResponseWriter, got string) {
	spec, _ := codes.Catalog.Lookup(codes.HostVersionMismatch)
	b, _ := json.Marshal(&versionRefusal{
		Code: string(codes.HostVersionMismatch), Want: protocol, Got: got, Remediation: spec.Remediation,
		Message: "this control plane speaks " + protocol + "; update " + behind(got),
	})
	w.Header().Set("Content-Type", "application/json")
	// RFC 9110 §15.5.22: a 426 names the protocol to upgrade to.
	w.Header().Set("Upgrade", protocol)
	w.Header().Set("Connection", "Upgrade")
	w.WriteHeader(spec.Status)
	_, _ = w.Write(b)
}

// behind names the side to update when a host asked for got.
func behind(got string) string {
	major, ok := strings.CutPrefix(got, protocolPrefix)
	n, err := strconv.Atoi(major)
	switch {
	case !ok || err != nil || n == hostapi.Version.Major:
		return "the host or the control plane, so both speak it"
	case n < hostapi.Version.Major:
		return "the host"
	default:
		return "the control plane"
	}
}

// RefusedError is the control plane's HTTP refusal of a host's upgrade, enrolment or renewal.
type RefusedError struct {
	Code        string
	Message     string
	Remediation string
	// Want and Got are a version refusal's protocols.
	Want   string
	Got    string
	Status int
	// RetryAfter is the envelope's wait before a retry; 0 is none.
	RetryAfter time.Duration
}

func (e *RefusedError) Error() string {
	if e.Want != "" || e.Got != "" {
		return fmt.Sprintf("the control plane refused the connection: status %d (%s): it speaks %s and this host %s: %s. %s", e.Status, e.Code, e.Want, e.Got, e.Message, e.Remediation)
	}
	return fmt.Sprintf("the control plane refused the connection: status %d (%s): %s. %s", e.Status, e.Code, e.Message, e.Remediation)
}

// refusedFrom reads a refusal: a 426 by its own shape, any other as the
// envelope, and a body that is neither as code unknown with its text.
func refusedFrom(status int, body []byte) *RefusedError {
	if status == http.StatusUpgradeRequired {
		var v versionRefusal
		if json.Unmarshal(body, &v) == nil && v.Code != "" {
			return &RefusedError{
				Status: status, Code: clean(v.Code, 64), Message: clean(v.Message, 512), Remediation: clean(v.Remediation, 512),
				Want: clean(v.Want, 64), Got: clean(v.Got, 64),
			}
		}
	} else if env, err := httpwire.DecodeEnvelope(body); err == nil {
		return &RefusedError{
			Status: status, Code: clean(string(env.Code), 64), Message: clean(env.Message, 512), Remediation: clean(env.Remediation, 512),
			RetryAfter: time.Duration(min(env.RetryAfterMS, maxRetryAfter.Milliseconds())) * time.Millisecond,
		}
	}
	return &RefusedError{Status: status, Code: "unknown", Message: clean(string(body), 256)}
}

// maxRetryAfter bounds the wait a refusal asks for; /enrol's limiter waits
// at most a minute.
const maxRetryAfter = 5 * time.Minute

func clean(s string, n int) string { return textsafe.SanitizeSingleLineBounded(s, n) }
