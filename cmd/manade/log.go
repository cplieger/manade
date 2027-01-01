package main

import (
	"io"
	"log/slog"

	"github.com/cplieger/go/core/envx"
	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/httpclient/v2"
)

// logTo has the program log to w in the form of LOG_FORMAT, and answers the level it writes.
// failed, where it is not nil, hears the name of each line at ERROR.
func logTo(w io.Writer, failed func(event string)) *slog.LevelVar {
	form, known := slogx.ParseFormat(envx.String(envx.K("LOG_FORMAT")), slogx.JSON)
	level := logAs(w, form, failed)
	if !known {
		slog.Warn("settings.value.refused", "setting", "LOG_FORMAT", "detail", "it is neither json nor text, so the log is JSON")
	}
	return level
}

// logAs has each line about a call that failed say the cause in one word beside the
// sentence, such as cause=refused.
func logAs(w io.Writer, form slogx.Format, failed func(event string)) *slog.LevelVar {
	return slogx.Setup(slogx.Options{Output: w, Format: form, Cause: httpclient.CauseWord, Errors: failed})
}
