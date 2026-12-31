package wire

import (
	"time"

	"github.com/cplieger/go/health/v2"
)

// StatusView is what is wrong now, and what manade does.
type StatusView struct {
	StartedAt time.Time `json:"started_at"`
	Version   string    `json:"version"`
	// TimeZone is the one that manade goes by, such as Europe/Paris: that of the settings,
	// else the clock of the container. It is left out where that clock has no name.
	TimeZone string `json:"time_zone,omitempty"`
	// Conditions are what is wrong. status.codes.all has what each code means.
	Conditions []health.Condition `json:"conditions"`
	Jobs       JobCounts          `json:"jobs"`
	// Running says that the pool works by the settings as they are saved.
	Running bool `json:"running"`
}

// JobCounts is how many jobs run and wait.
type JobCounts struct {
	Running int32 `json:"running"`
	Waiting int32 `json:"waiting"`
}
