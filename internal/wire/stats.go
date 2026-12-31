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
	// Zone is whose midnight a day begins at, by its IANA name such as Europe/Paris, the
	// one of the settings where it is left out.
	Zone Text `json:"zone,omitempty"`
	// Account is the person or the organization at GitHub whose repository it is, by name.
	Account    Texts `json:"account,omitempty"`
	Repository Texts `json:"repository,omitempty"`
	Profile    Texts `json:"profile,omitempty"`
	Host       Texts `json:"host,omitempty"`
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
	Q httpwire.Search `json:"q,omitempty"`
	Counted
	httpwire.Page
	httpwire.AskCounts
}

// JobStats is how one job of a workflow went in the window.
type JobStats struct {
	Repository string `json:"repository"`
	// Workflow is the file that has the job, as GitHub names it, without the branch. For a
	// workflow that others call that is the called one, so its callers in a repository are
	// counted together.
	Workflow string `json:"workflow,omitempty"`
	Job      string `json:"job"`
	Profile  string `json:"profile"`
	// Runs are all that ended, Failed those that GitHub calls failed, and OutOfMemory
	// those that had too little, by what their kind had then.
	Runs        int32 `json:"runs"`
	Failed      int32 `json:"failed"`
	OutOfMemory int32 `json:"out_of_memory"`
	// RunnerTime is how long they ran together. One whose runner was lost adds nothing.
	RunnerTime config.Millis `json:"runner_time_ms"`
	// Waited and Ran are left out where nobody knows any.
	Waited *Times `json:"waited,omitempty"`
	Ran    *Times `json:"ran,omitempty"`
	// Used is left out where no machine said it.
	Used *JobUsage `json:"used,omitempty"`
}

// Times are the median, and what 95 of 100 jobs stay within.
type Times struct {
	Median config.Millis `json:"p50_ms"`
	P95    config.Millis `json:"p95_ms"`
}

// JobUsage is what a job used, beside what its kind has now. What nobody knows is left out,
// and so is a kind that is gone. Where the kind had something else before, the runs from
// then do not compare with it.
type JobUsage struct {
	// Measured is how many of the runs a machine measured the memory of.
	Measured int32 `json:"measured"`
	// Memory is what 95 of 100 runs stayed within, and MostMemory the most of all, each by
	// the highest of a look every second, without what the machine keeps of files. One that
	// ran out of memory needed more than it says.
	Memory     config.Amount `json:"p95_memory_bytes,omitempty"`
	MostMemory config.Amount `json:"most_memory_bytes,omitempty"`
	OfMemory   config.Amount `json:"of_memory_bytes,omitempty"`
	// Processors are in thousandths of one: a run counts with its average while it ran, and
	// 95 of 100 runs stayed within this. A run can have used many more for
	// a while, and the runner's own work counts with it, which is much for a job of seconds.
	Processors   config.Amount `json:"p95_milli_cpus,omitempty"`
	OfProcessors config.Amount `json:"of_milli_cpus,omitempty"`
}
