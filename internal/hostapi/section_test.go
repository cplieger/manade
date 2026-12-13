package hostapi

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cplieger/go/errcode"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/codes"
)

func TestSectionHash(t *testing.T) {
	t.Parallel()
	hash := func(t *testing.T, settings string, revision Revision) string {
		t.Helper()
		s := Section{Settings: []byte(settings), Revision: revision}
		h, err := s.Hash()
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	base := hash(t, `{"hosts": {"nas": {"dns": ["9.9.9.9"]}}, "images": {"refresh": "1h"}}`, 1)
	t.Run("keyOrderAndSpacing", func(t *testing.T) {
		if got := hash(t, `{"images":{"refresh":"1h"},"hosts":{"nas":{"dns":["9.9.9.9"]}}}`, 1); got != base {
			t.Errorf("hash %s, want %s: the canonical form ignores order and spacing", got, base)
		}
	})
	t.Run("revision", func(t *testing.T) {
		if got := hash(t, `{"hosts": {"nas": {"dns": ["9.9.9.9"]}}, "images": {"refresh": "1h"}}`, 9); got != base {
			t.Errorf("hash %s, want %s: a revision is not the settings", got, base)
		}
	})
	t.Run("aValue", func(t *testing.T) {
		if got := hash(t, `{"hosts": {"nas": {"dns": ["9.9.9.10"]}}, "images": {"refresh": "1h"}}`, 1); got == base {
			t.Error("another resolver hashes the same")
		}
	})
	t.Run("sha256Hex", func(t *testing.T) {
		// SHA-256 of the canonical form {"a":1}.
		if got := hash(t, `{ "a" : 1 }`, 0); got != "015abd7f5cc57a2dd94b7590f04ad8084273905ee33ec5cebeae62276a97f862" {
			t.Errorf("hash = %s", got)
		}
	})
	t.Run("notJSON", func(t *testing.T) {
		s := Section{Settings: []byte(`{"a":`)}
		if _, err := s.Hash(); err == nil {
			t.Error("a broken section hashed")
		}
	})
}

func TestPutSection(t *testing.T) {
	t.Run("answersHowItApplies", func(t *testing.T) {
		b := &fakeBackend{section: func(*Section) (SectionAnswer, error) {
			return SectionAnswer{Hash: "h1", Applies: SectionPendingDrain, Waiting: []string{"r1"}}, nil
		}}
		c := linkClient(t, b)
		ans, err := c.PutSection(t.Context(), &Section{Settings: []byte(`{"hosts": {"nas": {}}}`), Revision: 4})
		if err != nil || ans.Applies != SectionPendingDrain || ans.Hash != "h1" || len(ans.Waiting) != 1 {
			t.Errorf("answer = %+v, %v", ans, err)
		}
		if len(b.sections) != 1 || b.sections[0].Revision != 4 || !strings.Contains(string(b.sections[0].Settings), `"nas"`) {
			t.Errorf("the backend got %+v", b.sections)
		}
	})
	t.Run("aRefusalNamesEachField", func(t *testing.T) {
		b := &fakeBackend{err: &SectionRefusedError{Errors: []httpwire.EnvelopeField{
			{Path: "hosts[nas].egress.allow[0].to", Code: codes.SectionRefused, Message: "outside MANADE_ALLOW_PRIVATE"},
			{Path: "profiles[p.v1].memory", Code: codes.SectionRefused, Message: "not a size"},
		}}}
		_, err := linkClient(t, b).PutSection(t.Context(), &Section{Settings: []byte(`{}`)})
		sr, ok := errors.AsType[*SectionRefusedError](err)
		if !ok || len(sr.Errors) != 2 || sr.Errors[0].Path != "hosts[nas].egress.allow[0].to" || sr.Errors[1].Path != "profiles[p.v1].memory" {
			t.Fatalf("err = %#v", err)
		}
		for _, fe := range sr.Errors {
			if fe.Code != codes.SectionRefused || fe.Message == "" || strings.Contains(fe.Message, "MANADE_ALLOW_PRIVATE") {
				t.Errorf("field %+v, want section_refused with the wire's own sentence", fe)
			}
		}
	})
	t.Run("aRefusalIs422", func(t *testing.T) {
		srv := serve(t, &fakeBackend{err: &SectionRefusedError{Errors: []httpwire.EnvelopeField{{Path: "hosts", Code: codes.SectionRefused, Message: "x"}}}})
		r, body := do(t, http.MethodPut, srv.URL+"/v1/section", `{"settings": {}, "revision": 1}`)
		if e := errorOf(t, body); r.StatusCode != http.StatusUnprocessableEntity || e.Code != codes.SectionRefused || len(e.Fields) != 1 {
			t.Errorf("status %d, body %s", r.StatusCode, body)
		}
	})
	t.Run("aRefusalTravelsAsFieldFacts", func(t *testing.T) {
		srv := serve(t, &fakeBackend{err: &SectionRefusedError{Errors: []httpwire.EnvelopeField{
			{Path: "hosts[nas].dns", Code: "invalid", Message: "no answer"},
			{Path: "settings", Code: errcode.FieldMalformed, Message: "want one JSON object"},
			{Path: "hosts.nas-1.dns", Code: codes.SectionRefused, Message: "no answer"},
		}}})
		r, body := do(t, http.MethodPut, srv.URL+"/v1/section", `{"settings": {}, "revision": 1}`)
		e := errorOf(t, body)
		if r.StatusCode != http.StatusUnprocessableEntity || e.Code != codes.SectionRefused {
			t.Fatalf("status %d, body %s", r.StatusCode, body)
		}
		got := make([]string, len(e.Fields))
		for i, fe := range e.Fields {
			got[i] = fe.Path + " " + string(fe.Code)
		}
		if want := []string{"hosts[nas].dns section_refused", "settings malformed"}; !slices.Equal(got, want) {
			t.Errorf("fields %q, want %q", got, want)
		}
	})
	t.Run("waitingForTheFirstSection", func(t *testing.T) {
		b := &fakeBackend{err: ErrWaitingForSection}
		srv := serve(t, b)
		r, body := do(t, http.MethodGet, srv.URL+"/v1/runners", "")
		if e := errorOf(t, body); r.StatusCode != http.StatusServiceUnavailable || e.Code != codes.WaitingForSection {
			t.Errorf("status %d, body %s", r.StatusCode, body)
		}
		if _, err := linkClient(t, b).Runners(t.Context()); !errors.Is(err, ErrWaitingForSection) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("startingOnItsSection", func(t *testing.T) {
		// A deadline already passed: the refusal is still the host's, not a
		// probe timeout.
		b := &fakeBackend{err: ErrStarting, deadline: time.Nanosecond}
		r, body := do(t, http.MethodPost, serve(t, b).URL+"/v1/probe", "")
		if e := errorOf(t, body); r.StatusCode != http.StatusServiceUnavailable || e.Code != codes.Starting {
			t.Errorf("status %d, body %s", r.StatusCode, body)
		}
		if _, err := linkClient(t, b).PutSection(t.Context(), &Section{Settings: []byte(`{}`)}); !errors.Is(err, ErrStarting) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("applyingTheSectionBefore", func(t *testing.T) {
		b := &fakeBackend{err: ErrApplying}
		r, body := do(t, http.MethodPut, serve(t, b).URL+"/v1/section", `{"settings": {}, "revision": 2}`)
		if e := errorOf(t, body); r.StatusCode != http.StatusServiceUnavailable || e.Code != codes.Applying {
			t.Errorf("status %d, body %s", r.StatusCode, body)
		}
		if _, err := linkClient(t, b).PutSection(t.Context(), &Section{Settings: []byte(`{}`)}); !errors.Is(err, ErrApplying) {
			t.Errorf("err = %v", err)
		}
	})
	for name, tc := range map[string]struct {
		body   string
		code   errcode.Code
		status int
	}{
		"settingsNotAnObject": {`{"settings": [], "revision": 1}`, codeInvalidBody, http.StatusBadRequest},
		"noSettings":          {`{"revision": 1}`, codeInvalidBody, http.StatusBadRequest},
		"unknownField":        {`{"settings": {}, "revision": 1, "hash": "x"}`, codeInvalidBody, http.StatusBadRequest},
		"overTheLimit":        {`{"settings": {"x": "` + strings.Repeat("x", SectionLimit) + `"}}`, "body_too_large", http.StatusRequestEntityTooLarge},
	} {
		t.Run(name, func(t *testing.T) {
			b := &fakeBackend{}
			r, out := do(t, http.MethodPut, serve(t, b).URL+"/v1/section", tc.body)
			if r.StatusCode != tc.status || errorOf(t, out).Code != tc.code || len(b.sections) != 0 {
				t.Errorf("status %d, body %.200s, the backend got %d", r.StatusCode, out, len(b.sections))
			}
		})
	}
	t.Run("settingsNotAnObjectNamesTheField", func(t *testing.T) {
		_, out := do(t, http.MethodPut, serve(t, &fakeBackend{}).URL+"/v1/section", `{"settings": "x", "revision": 1}`)
		if f := errorOf(t, out).Fields; len(f) != 1 || f[0].Path != "settings" || f[0].Code != errcode.FieldMalformed {
			t.Errorf("fields %+v, want settings malformed", f)
		}
	})
	t.Run("aSectionLargerThanARequest", func(t *testing.T) {
		b := &fakeBackend{}
		big := `{"settings": {"x": "` + strings.Repeat("x", 2*requestLimit) + `"}, "revision": 1}`
		if r, out := do(t, http.MethodPut, serve(t, b).URL+"/v1/section", big); r.StatusCode != http.StatusOK {
			t.Errorf("status %d, body %.200s", r.StatusCode, out)
		}
	})
}

// The restart announcement is the events stream's last frame.
func TestEventsAnnounceARestart(t *testing.T) {
	b := &fakeBackend{changes: make(chan Runner), restarting: make(chan struct{})}
	srv := serve(t, b)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/v1/events", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	frames := eventFrames(t, resp)
	if _, ok := frames(); !ok {
		t.Fatal("no first frame")
	}
	close(b.restarting)
	var last Event
	n := 0
	for {
		ev, ok := frames()
		if !ok {
			break
		}
		last = ev
		n++
	}
	if n == 0 || last.Type != EventRestarting || last.InstanceID != "inst-1" || last.Time.IsZero() {
		t.Errorf("last frame = %+v after %d frames, want the restart", last, n)
	}
}

// AwaitStreams holds a restart until each open events stream has sent its
// last frame and returned, and no longer than two write timeouts.
func TestAwaitStreamsHoldsARestartForTheLastFrame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := &fakeBackend{changes: make(chan Runner), restarting: make(chan struct{})}
		s := NewServer(b, "inst-1", nil)
		start := time.Now()
		s.AwaitStreams(t.Context())
		if took := time.Since(start); took != 0 {
			t.Errorf("with no stream open, AwaitStreams took %s", took)
		}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://host/v1/events", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := overH2C(t, s.Handler()).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		frames := eventFrames(t, resp)
		if _, ok := frames(); !ok {
			t.Fatal("no first frame")
		}
		awaited := make(chan struct{})
		go func() {
			s.AwaitStreams(t.Context())
			close(awaited)
		}()
		synctest.Wait()
		select {
		case <-awaited:
			t.Fatal("AwaitStreams returned while a stream was open")
		default:
		}
		close(b.restarting)
		var last Event
		for {
			ev, ok := frames()
			if !ok {
				break
			}
			last = ev
		}
		if last.Type != EventRestarting {
			t.Errorf("last frame = %+v, want the restart", last)
		}
		synctest.Wait()
		select {
		case <-awaited:
		default:
			t.Error("AwaitStreams still waits after the stream returned")
		}
	})
	synctest.Test(t, func(t *testing.T) {
		b := &fakeBackend{changes: make(chan Runner), restarting: make(chan struct{})}
		s := NewServer(b, "inst-1", nil)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://host/v1/events", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := overH2C(t, s.Handler()).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if _, ok := eventFrames(t, resp)(); !ok {
			t.Fatal("no first frame")
		}
		start := time.Now()
		s.AwaitStreams(t.Context())
		if took, want := time.Since(start), 2*quickTimeout; took != want {
			t.Errorf("a stream that never ends held AwaitStreams %s, want %s", took, want)
		}
	})
}
