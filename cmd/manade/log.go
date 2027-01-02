package main

import (
	"io"
	"log/slog"

	"github.com/cplieger/go/core/envx"
	"github.com/cplieger/go/core/slogx"
	"github.com/cplieger/go/httpclient/v2"
)

// logHost has a machine log to w in the form of LOG_FORMAT, and answers the level it writes.
func logHost(w io.Writer) *slog.LevelVar {
	form, known := slogx.ParseFormat(envx.String(envx.K("LOG_FORMAT")))
	level, _ := logAs(w, form, nil)
	if !known {
		slog.Warn("settings.value.refused", "setting", "LOG_FORMAT", "detail", "it is neither json nor text, so the log is JSON")
	}
	return level
}

// logAs has each line about a call that failed say the cause in one word beside the
// sentence, such as cause=refused. failed, where it is not nil, hears the name of each line
// at ERROR.
func logAs(w io.Writer, form slogx.Format, failed func(event string)) (*slog.LevelVar, *slogx.FormatVar) {
	return slogx.Setup(slogx.Options{Output: w, Format: form, Cause: httpclient.CauseWord, Errors: failed})
}
