package hostlink

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/cplieger/manade/internal/connerr"
)

// EnrolRequest is /enrol's body.
type EnrolRequest struct {
	// Token is the token's secret, unpadded base64url.
	Token string `json:"token"`
	Name  string `json:"name"`
	// CSR is the certificate request's DER.
	CSR []byte `json:"csr"`
}

// Issued is what /enrol and /renew answer: the host's certificate and the
// pool CA's, DER.
type Issued struct {
	Certificate []byte `json:"certificate"`
	CA          []byte `json:"ca"`
}

// callTimeout bounds a pre-upgrade call's request and answer, a var so a test
// can shorten it.
var callTimeout = handshakeTimeout

// issuedLimit caps an answer as the host reads it: two certificates
// with ML-DSA-65 keys are under 15 KiB.
const issuedLimit = 32 << 10

// Enrol sends /enrol on conn, a TLS connection the host opened with
// JoinTLS, and answers the certificates, a *RefusedError for any other
// HTTP answer, or the error that ended the call before an answer, which
// may be a TLS alert read in place of it.
func Enrol(ctx context.Context, conn net.Conn, q *EnrolRequest) (*Issued, error) {
	b, err := json.Marshal(q)
	if err != nil {
		return nil, err
	}
	return call(ctx, conn, EnrolPath, b)
}

// Renew sends /renew on conn, a TLS connection the host's identity opened,
// with the same answers as Enrol. The connection stays usable for the
// upgrade after any HTTP answer, and is not after an error.
func Renew(ctx context.Context, conn net.Conn) (*Issued, error) {
	return call(ctx, conn, RenewPath, nil)
}

// exchange sends req on conn and reads its answer with the reader it also returns. Whoever
// refuses a certificate says why in an alert and closes at once, so the write can fail while
// the alert is here already, and that is the error then.
func exchange(conn net.Conn, req *http.Request) (*http.Response, *bufio.Reader, error) {
	werr := req.Write(conn)
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, req)
	if err != nil && werr != nil && ClassifyDial(err) == DialFailed {
		err = werr
	}
	return resp, br, err
}

// call sends one HTTP/1.1 POST on conn and reads its answer inside
// handshakeTimeout, leaving the connection with no deadline after it.
func call(ctx context.Context, conn net.Conn, path string, body []byte) (*Issued, error) {
	if err := conn.SetDeadline(time.Now().Add(callTimeout)); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://manade"+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, _, err := exchange(conn, req)
	if err != nil {
		return nil, connerr.Wrap(path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, issuedLimit))
	if err != nil {
		return nil, connerr.Wrap(path+"'s answer", err)
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, refusedFrom(resp.StatusCode, raw)
	}
	var is Issued
	if err := json.Unmarshal(raw, &is); err != nil || len(is.Certificate) == 0 || len(is.CA) == 0 {
		return nil, &RefusedError{Status: resp.StatusCode, Code: "unknown", Message: path + " answered 200 with no certificates"}
	}
	return &is, nil
}
