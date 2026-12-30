package main

import (
	"io"
	"log/slog"

	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/httpclient/v2"
)

// logTo has the program log to w, and answers the level it writes. A line about a call that
// failed has one word for the cause beside the sentence, such as cause=refused.
func logTo(w io.Writer) *slog.LevelVar {
	return slogx.Setup(slogx.Options{Output: w, Cause: httpclient.CauseWord})
}
