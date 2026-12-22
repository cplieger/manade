package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/cplieger/go/httpclient/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/go/ownersock"
)

// answerLimit bounds an admin answer's body.
const answerLimit = 64 << 10

// RefusedError is the admin socket's refusal of a call.
type RefusedError struct {
	Envelope httpwire.Envelope
	Status   int
}

func (e *RefusedError) Error() string {
	return fmt.Sprintf("the admin socket answered %d %s: %s", e.Status, e.Envelope.Code, e.Envelope.Message)
}

// CreateHostToken asks the admin socket at path for q's join token. A
// socket it cannot reach answers an *ownersock.Error, a refusal a
// *RefusedError.
func CreateHostToken(ctx context.Context, path string, q *HostTokenRequest) (JoinToken, error) {
	body, err := json.Marshal(q)
	if err != nil {
		return JoinToken{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://admin/hosts/issue-token", bytes.NewReader(body))
	if err != nil {
		return JoinToken{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := ownersock.Client(path).Do(req)
	if err != nil {
		return JoinToken{}, err
	}
	defer resp.Body.Close()
	b, err := httpclient.ReadLimitedBody(resp.Body, answerLimit)
	if err != nil {
		return JoinToken{}, fmt.Errorf("the admin socket's answer: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		env, err := httpwire.DecodeEnvelope(b)
		if err != nil {
			return JoinToken{}, fmt.Errorf("the admin socket answered %d with no error envelope", resp.StatusCode)
		}
		return JoinToken{}, &RefusedError{Envelope: env, Status: resp.StatusCode}
	}
	var t JoinToken
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&t); err != nil {
		return JoinToken{}, fmt.Errorf("the admin socket's answer: %w", err)
	}
	return t, nil
}
