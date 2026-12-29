package wire

import (
	"github.com/cplieger/go/chartdata/v2"
	"github.com/cplieger/go/httpwire"
	"github.com/cplieger/manade/internal/config"
)

// WindowDays is how many days to count.
type WindowDays int32

// Range is up to as long as the history can keep a job.
func (WindowDays) Range() (least, most int64) { return 1, 3650 }

// Counted is which finished jobs to count. What is left out narrows nothing.
type Counted struct {
	// Days are the last ones, today among them, 30 where it is left out.
	Days WindowDays `json:"days,omitempty"`
	// Zone is whose midnight a day begins at, by its IANA name such as Europe/Paris, UTC
	// where it is left out.
	Zone       Text `json:"zone,omitempty"`
	Repository Text `json:"repository,omitempty"`
	Profile    Text `json:"profile,omitempty"`
	Host       Text `json:"host,omitempty"`
}

// SplitBy is what the jobs of a day are told apart by.
type SplitBy string

// Values are GitHub's verdict, and where and as what a job ran.
func (SplitBy) Values() []string { return []string{"result", "repository", "profile", "host"} }

// Bytes bounds one.
func (SplitBy) Bytes() (least, most int) { return 4, 10 }

// DaysQuery is what to count day by day.
type DaysQuery struct {
	Counted
	// By is result where it is left out.
	By SplitBy `json:"by,omitempty"`
}

// DayStats is a chart for each number, with a place for every day of the window.
type DayStats struct {
	// Jobs is how many ended, and RunnerTime how long they ran together, with a series for
	// each value of by, those with the most jobs first. Where there are more than five, the
	// fifth series is the rest together, "(others)". "(none)" are jobs that never came to a
	// machine.
	Jobs       chartdata.BinsFrame `json:"jobs"`
	RunnerTime chartdata.BinsFrame `json:"runner_time"`
	// Waited and Ran are the median, p50, and p95, what 95 of 100 jobs stay within, of the
	// jobs whose times are known. A day without one is a gap.
	Waited chartdata.SeriesFrame `json:"waited"`
	Ran    chartdata.SeriesFrame `json:"ran"`
}

// JobStatsQuery is a page of the jobs, those that ran longest together first.
type JobStatsQuery struct {
	Counted
	httpwire.Page
}

// JobStats is how one job of a workflow went in the window.
type JobStats struct {
	Repository string `json:"repository"`
	// Workflow is the workflow's file as GitHub names it, without the branch.
	Workflow string `json:"workflow,omitempty"`
	Job      string `json:"job"`
	Profile  string `json:"profile"`
	// Runs are all that ended, Failed those that GitHub calls failed, and OutOfMemory
	// those that ended because their kind has too little.
	Runs        int32 `json:"runs"`
	Failed      int32 `json:"failed"`
	OutOfMemory int32 `json:"out_of_memory"`
	// RunnerTime is how long they ran together.
	RunnerTime config.Millis `json:"runner_time_ms"`
	Waited     Times         `json:"waited"`
	Ran        Times         `json:"ran"`
	// Used is left out where no machine said it.
	Used *JobUsage `json:"used,omitempty"`
}

// Times are the median, and what 95 of 100 jobs stay within.
type Times struct {
	Median config.Millis `json:"p50_ms"`
	P95    config.Millis `json:"p95_ms"`
}

// JobUsage is what a job used, beside what its kind has now, which is left out where the
// kind is gone.
type JobUsage struct {
	// Measured is how many of the runs a machine measured the memory of.
	Measured int32 `json:"measured"`
	// Memory is the most that 95 of 100 runs used at any moment, and MostMemory the most of
	// all. One that ran out of memory needed more than it says.
	Memory     config.Amount `json:"p95_memory_bytes"`
	MostMemory config.Amount `json:"most_memory_bytes"`
	OfMemory   config.Amount `json:"of_memory_bytes,omitempty"`
	// Processors are used on average over the whole time, in thousandths of one. A job can
	// have used many more for a while.
	Processors   config.Amount `json:"milli_cpus"`
	OfProcessors config.Amount `json:"of_milli_cpus,omitempty"`
}
