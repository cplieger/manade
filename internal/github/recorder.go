package github

// Recorder takes the client's measurements. Its methods must be safe for
// concurrent use.
type Recorder interface {
	// GitHubError counts one failed call of op.
	GitHubError(op Op)
	// QueueRead counts one queued-jobs list read by its outcome.
	QueueRead(r ReadResult)
	// Foreign takes how many scale sets at the scope called scope manade did not make and
	// no profile there has the name of.
	Foreign(scope string, n int)
}

// Op names a GitHub call.
type Op string

// The calls a failure is counted against.
const (
	opSession    Op = "session"
	OpPoll       Op = "poll"
	opJIT        Op = "jit"
	opScaleSet   Op = "scaleset"
	opVisibility Op = "visibility"
	opQueue      Op = "queue"
	opVariable   Op = "variable"
	opRunnerEnd  Op = "runner_end"
	// OpAccount is a reading of what a key reaches, which its caller counts.
	OpAccount Op = "account"
)

// Ops is every Op.
var Ops = []Op{opSession, OpPoll, opJIT, opScaleSet, opVisibility, opQueue, opVariable, opRunnerEnd, OpAccount}

// ReadResult is one queued-jobs read's outcome. ReadUnchanged is a 304,
// which costs no primary rate limit.
type ReadResult string

// The read outcomes.
const (
	readChanged   ReadResult = "changed"
	ReadUnchanged ReadResult = "unchanged"
	readError     ReadResult = "error"
)

// ReadResults is every ReadResult.
var ReadResults = []ReadResult{readChanged, ReadUnchanged, readError}
