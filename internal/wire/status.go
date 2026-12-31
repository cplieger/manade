package wire

import (
	"time"

	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/status"
)

// StatusView is what is wrong now, and what manade does.
type StatusView struct {
	StartedAt time.Time `json:"started_at"`
	Version   string    `json:"version"`
	// TimeZone is the one that manade goes by, such as Europe/Paris: that of the settings,
	// else the clock of the container. It is left out where that clock has no name, and where
	// the store cannot be read.
	TimeZone string `json:"time_zone,omitempty"`
	// What is wrong. status.codes.all has what each code means.
	httpwire.Conditions[status.ConditionCode]
	// Jobs is left out where the store did not open, so that nobody knows.
	Jobs *JobCounts `json:"jobs,omitempty"`
	// Running says that the pool works by the settings as they are saved.
	Running bool `json:"running"`
}

// JobCounts is how many jobs run and wait.
type JobCounts struct {
	Running int32 `json:"running"`
	Queued  int32 `json:"queued"`
}
