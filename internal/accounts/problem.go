package accounts

import (
	"cmp"
	"errors"
	"slices"

	"github.com/cplieger/forgeapi/v3"
	"github.com/cplieger/forgeapi/v3/creds"
	"github.com/cplieger/manade/internal/store"
)

// The problems of a key or an account that last until somebody does something. Any other
// is a reading that failed on its way: forgeapi's code, or one of the two below.
const (
	// problemReconnect is a key with no text: it came out of a backup, or its
	// key file is another.
	problemReconnect = store.ProblemNoText
	// problemRefused is a key that GitHub does not take, or not for this, and problemScope
	// one that lacks a right for it.
	problemRefused = "refused"
	problemScope   = forgeapi.CodeScopeInsufficient
	// problemProxy is a proxy that takes no connection from manade, and problemCertificate a
	// certificate on the way to GitHub that is not to be trusted.
	problemProxy       = forgeapi.CodeProxyRefused
	problemCertificate = forgeapi.CodeTLSRefused
	// problemSuspended is an installation somebody suspended at GitHub.
	problemSuspended = "installation_suspended"
	// ProblemNotInstalled is an account the App is no longer installed at, so its key
	// reaches nothing there.
	ProblemNotInstalled = "not_installed"
	// problemNotReached is an account of which the token reaches no repository any more.
	problemNotReached = "not_reached"
	// problemNobody is a key that reaches no account.
	problemNobody = "reaches_nobody"

	// problemUnread is a reading that failed with no code, and problemLimited one for which
	// GitHub has had too many requests.
	problemUnread  = "unread"
	problemLimited = "rate_limited"
)

// ProblemOf is the code of a refusal.
func ProblemOf(err error) string {
	fe, ok := errors.AsType[*forgeapi.Error](err)
	switch {
	case errors.Is(err, creds.ErrRecordInvalid) || ok && fe.Code == forgeapi.CodeReconnectRequired:
		return problemReconnect
	case !ok:
		return problemUnread
	}
	switch fe.Kind {
	case forgeapi.KindUnauthorized, forgeapi.KindForbidden, forgeapi.KindNotFound, forgeapi.KindUnsupported, forgeapi.KindMoved:
		if fe.Code == problemScope {
			return problemScope
		}
		return problemRefused
	case forgeapi.KindRateLimited, forgeapi.KindDeferred:
		return problemLimited
	}
	return cmp.Or(fe.Code, problemUnread)
}

// NeedsReconnect reports whether err says that a key has no text to work with.
func NeedsReconnect(err error) bool { return err != nil && ProblemOf(err) == problemReconnect }

// UnusedProblems are those of a key that works and serves no account.
var UnusedProblems = []string{problemNobody, store.ProblemOthers}

// Unused reports whether problem is one of UnusedProblems.
func Unused(problem string) bool { return slices.Contains(UnusedProblems, problem) }

// Unread reports whether problem says nothing of the key or the account: the last reading
// failed on its way, the next one may not, and until then what was read before stands.
func Unread(problem string) bool {
	return problem != "" && !Unused(problem) &&
		!slices.Contains([]string{problemReconnect, problemRefused, problemScope, problemProxy, problemCertificate, problemSuspended, ProblemNotInstalled, problemNotReached}, problem)
}
