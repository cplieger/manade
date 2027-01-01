// Package codes holds manade's one error catalog: every code a manade
// listener answers, with its status and remediation.
package codes

import (
	"net/http"
	"reflect"

	"github.com/cplieger/access/accesswire"
	"github.com/cplieger/go/core/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/sse/v3"
	"github.com/cplieger/go/storewire/reachapi"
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
	RequestSignature errcode.Code = "request_signature"
)

// The codes of a join code that cannot be made: the address that a machine would dial is
// none, or nobody listens there.
const (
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
	// HostInUse is a machine to take away that kinds of job name, and ProfileInUse a
	// kind of job to take away that repositories have.
	HostInUse    errcode.Code = "host_in_use"
	ProfileInUse errcode.Code = "profile_in_use"
	// ProfileNameInUse is a kind of job to add under a name that one has.
	ProfileNameInUse errcode.Code = "profile_name_in_use"
	// The settings have no machine, kind of job or repository of this name. A save that names
	// such a machine or kind of job is refused with the first two at its field.
	HostUnknown       errcode.Code = "host_unknown"
	ProfileUnknown    errcode.Code = "profile_unknown"
	RepositoryUnknown errcode.Code = "repository_unknown"
	AccountUnknown    errcode.Code = "account_unknown"
	// HostTestUnknown is a test of a machine that is not there.
	HostTestUnknown errcode.Code = "host_test_unknown"
	// KeyFileMissing is a save of something that has to be sealed while the right key file is
	// not there.
	KeyFileMissing errcode.Code = "key_file_missing"
	// BrokenRunnerUnknown is a runner that broke without a job and is not there, or has not
	// left what somebody asks for.
	BrokenRunnerUnknown errcode.Code = "broken_runner_unknown"
	// ConnectionUnknown is a key for GitHub that is not there.
	ConnectionUnknown errcode.Code = "connection_unknown"
	// RunUnknown is a finished job that is not there, or that left nothing.
	RunUnknown errcode.Code = "run_unknown"
	// JobUnknown is a job that neither runs nor waits, JobNotStarted one with no runner
	// yet, and JobOutOfReach one on a machine that does not answer.
	JobUnknown    errcode.Code = "job_unknown"
	JobNotStarted errcode.Code = "job_not_started"
	JobOutOfReach errcode.Code = "job_out_of_reach"
	// ZoneUnknown is a time zone that there is not.
	ZoneUnknown errcode.Code = "zone_unknown"
	// NameNotTaken is a take-over of what is not in the way.
	NameNotTaken errcode.Code = "name_not_taken"
	// ProfileNotUp is a kind of job that runs on no machine that is connected and answers.
	ProfileNotUp errcode.Code = "profile_not_up"
	// PoolBehind is an act on what the settings say, while the pool does not run by the
	// newest ones yet.
	PoolBehind errcode.Code = "pool_behind"
	// HostNotUp is a machine that is not connected, or that is still starting.
	HostNotUp errcode.Code = "host_not_up"
)

// The codes of a GitHub App that is made through GitHub's form.
const (
	// AppFormEnded is a form that is not open.
	AppFormEnded errcode.Code = "app_form_ended"
	// AppCodeRefused is a code that GitHub does not take.
	AppCodeRefused errcode.Code = "app_code_refused"
	// AppNotFetched is a code that could not be turned in now, and still can be.
	AppNotFetched errcode.Code = "app_not_fetched"
	// AppKeyLost is an App whose key is perhaps not kept, and nobody can fetch it again.
	AppKeyLost errcode.Code = "app_key_lost"
)

// AppAt says where to look for the App whose key was lost.
type AppAt struct {
	// Page is where GitHub lists it, and Problem a code for what went wrong, left out where
	// the log says it.
	Page    string `json:"page"`
	Problem string `json:"problem,omitempty"`
}

// NotReached says why a key does not get an account.
type NotReached struct {
	// Problem is a code for what GitHub has against the key there, left out where the
	// account is not among those that the key reaches.
	Problem string `json:"problem,omitempty"`
}

// InUse says who still needs what somebody wants to take away.
type InUse struct {
	By []string `json:"by"`
}

// StreamingUnsupported is sse's code for a response writer that cannot stream.
const StreamingUnsupported errcode.Code = "streaming_unsupported"

const rejoin = "Give the host a new join code."

// The five codes without NoEffect answer a failed enrolment, which counts
// against its sender (internal/enrol).
var own = map[errcode.Code]httpwire.Spec{
	AccountNotReached:   {Status: http.StatusConflict, Detail: reflect.TypeFor[NotReached](), Remediation: "Where detail has a problem, GitHub refuses the key there, so repair that first. Else choose an account that the key lists in also_reaches.", NoEffect: true},
	AppFormEnded:        {Status: http.StatusConflict, Remediation: "See first whether the App stands at GitHub already. While the code counts, which is an hour, a new form takes it too: send the new state with the same code. Else delete the App there and start again.", NoEffect: true},
	AppCodeRefused:      {Status: http.StatusConflict, Remediation: "Compare the code with the address in the browser: the form is open still, so the right one can be sent. A code counts once and for an hour. When it is over, see whether connections.list has the App, else delete it at GitHub and start again.", NoEffect: true},
	AppNotFetched:       {Status: http.StatusBadGateway, Detail: reflect.TypeFor[NotReached](), Remediation: "Send the same state and code again: detail says what kept GitHub from answering.", NoEffect: true},
	AppKeyLost:          {Status: http.StatusBadGateway, Detail: reflect.TypeFor[AppAt](), Remediation: "See first whether connections.list has the App. If not, it stands at GitHub, on the page that detail names, or was never made: make a private key for it there and connect it with forge.connect, or delete it and start again."},
	ProfileNameInUse:    {Status: http.StatusConflict, Remediation: "Choose another name, or save the kind of job that has this one.", NoEffect: true},
	BrokenRunnerUnknown: {Status: http.StatusNotFound, Remediation: "List the broken runners of the machine. Each one says what it has left, and they go after a time.", NoEffect: true},
	KeyFileMissing:      {Status: http.StatusServiceUnavailable, Remediation: "Put the right key file back, or mount the disk that it is on, and restart manade. Without it no key for GitHub can be kept.", NoEffect: true},
	HostTestUnknown:     {Status: http.StatusNotFound, Remediation: "List the tests of the machine, and name one of them. They go after 30 days.", NoEffect: true},
	HostUnknown:         {Status: http.StatusNotFound, Remediation: "Name one of the machines that there are, or add this one first.", NoEffect: true},
	ProfileUnknown:      {Status: http.StatusNotFound, Remediation: "Name one of the kinds of job that there are, or add this one first.", NoEffect: true},
	RepositoryUnknown:   {Status: http.StatusNotFound, Remediation: "List the repositories, and name one of them. One that is missing there is read once a key for GitHub reaches it.", NoEffect: true},
	AccountUnknown:      {Status: http.StatusNotFound, Remediation: "List the accounts, and name one of them. One that is missing there is read once a key for GitHub reaches it.", NoEffect: true},
	ConnectionUnknown:   {Status: http.StatusNotFound, Remediation: "List the keys for GitHub, and name one of them.", NoEffect: true},
	RunUnknown:          {Status: http.StatusNotFound, Remediation: "List the finished jobs, and name one of them. What a failed one left goes earlier than its line.", NoEffect: true},
	JobUnknown:          {Status: http.StatusNotFound, Remediation: "List the jobs that run or wait, or read the finished job of this number.", NoEffect: true},
	JobNotStarted:       {Status: http.StatusConflict, Remediation: "Cancel its workflow run at GitHub, or try again once the job runs.", NoEffect: true},
	JobOutOfReach:       {Status: http.StatusConflict, Remediation: "Bring the machine back, or cancel the workflow run at GitHub.", NoEffect: true},
	ZoneUnknown:         {Status: http.StatusBadRequest, Remediation: "Name the zone as the IANA list does, such as Europe/Paris, or leave it out for the one in the settings.", NoEffect: true},
	NameNotTaken:        {Status: http.StatusConflict, Remediation: "Read status.get again: it names what is in the way now, if anything is.", NoEffect: true},
	ProfileNotUp:        {Status: http.StatusConflict, Remediation: "Try again once a machine that the kind of job names is connected. A machine looks for a newer image by itself when it comes back.", NoEffect: true},
	PoolBehind:          {Status: http.StatusConflict, Remediation: "Try again in a moment. running in the answer for the machine or repository says when it works by them.", NoEffect: true},
	HostNotUp:           {Status: http.StatusConflict, Remediation: "Try again once the machine is connected and has its settings.", NoEffect: true},
	HostVersionMismatch: {Status: http.StatusUpgradeRequired, Remediation: "Update the host or the control plane, whichever is behind.", NoEffect: true},
	CertificateRequired: {Status: http.StatusForbidden, Remediation: "Enrol the host with a join code first; only an enrolled host's certificate reaches this route.", NoEffect: true},
	NameMismatch:        {Status: http.StatusForbidden, Remediation: "Run the host under the name its certificate or join code was made for."},
	HostNameInUse:       {Status: http.StatusConflict, Remediation: "Give this host another name, or take away the host that has the name.", NoEffect: true},
	Unavailable:         {Status: http.StatusServiceUnavailable, Remediation: "Retry; the host retries on its own.", NoEffect: true},
	TokenUnknown:        {Status: http.StatusForbidden, Remediation: rejoin},
	TokenExpired:        {Status: http.StatusForbidden, Remediation: rejoin},
	TokenUsed:           {Status: http.StatusForbidden, Remediation: rejoin},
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
	HostAddressUnusable: {Status: http.StatusConflict, Remediation: "Set installation.host_address as the message says, then ask for the join code again.", NoEffect: true},
	HostListenerDown:    {Status: http.StatusConflict, Remediation: "Bring the host listener up as the message says, then ask for the join code again.", NoEffect: true},
}

// Catalog is the catalog every manade listener writes its errors through.
var Catalog = build()

func build() *httpwire.Catalog {
	c, err := httpwire.NewCatalog(httpwire.PlainSpecs(sse.CodeSpecs()), accesswire.Specs(), accesswire.RouteSpecs(), reachapi.Specs(), rules(), own)
	if err != nil {
		panic(err)
	}
	return c
}
