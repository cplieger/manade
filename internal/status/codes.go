// Package status derives what is wrong with manade now, from its store, the pool and its
// listeners. It keeps nothing but when each condition began.
package status

import (
	"slices"

	"github.com/cplieger/go/health/v2"
	"github.com/cplieger/go/httpserver/v3"
	"github.com/cplieger/go/sqlitestore"
	"github.com/cplieger/go/sqlitestore/backup"
	"github.com/cplieger/manade/internal/accounts"
	"github.com/cplieger/manade/internal/pool"
)

// ConditionCode is the kind of a condition.
type ConditionCode string

// Values are the names of Codes.
func (ConditionCode) Values() []string { return Codes.Names() }

const (
	codeHostDisconnected     ConditionCode = "host_disconnected"
	codeHostTestFailed       ConditionCode = "host_test_failed"
	codeHostStopped          ConditionCode = "host_stopped"
	codeHostSettings         ConditionCode = "host_settings_not_applied"
	codeHostWaits            ConditionCode = "host_waits_for_jobs"
	codeHostRoom             ConditionCode = "host_room_too_large"
	codeHostMemory           ConditionCode = "host_without_memory_limit"
	codeHostLimits           ConditionCode = "host_limits_not_enforced"
	codeHostCertificate      ConditionCode = "host_certificate_not_renewed"
	codeHostListenerDown     ConditionCode = "host_listener_down"
	codeProfileStopped       ConditionCode = "profile_stopped"
	codeProfileNotReady      ConditionCode = "profile_not_ready"
	codeRunnerOutdated       ConditionCode = "runner_outdated"
	codeNoConnection         ConditionCode = "no_connection"
	codeConnectionUnusable   ConditionCode = "connection_unusable"
	codeConnectionUnused     ConditionCode = "connection_unused"
	codeConnectionUnread     ConditionCode = "connection_unread"
	codeAccountUnreadable    ConditionCode = "account_unreadable"
	codeAccountNoKey         ConditionCode = "account_without_key"
	codeQueueUnread          ConditionCode = "queue_unread"
	codeAccountRightsMissing ConditionCode = "account_rights_missing"
	codeNameTaken            ConditionCode = "name_taken"
	codePlaceNotServed       ConditionCode = "place_not_served"
	codeRunnerVariableNotSet ConditionCode = "runner_variable_not_set"
	codeJobsUnmatched        ConditionCode = "jobs_without_profile"
	codeSettingsUnreadable   ConditionCode = "settings_unreadable"
	codeSettingsUnconfirmed  ConditionCode = "settings_unconfirmed"
	codeHistoryUnconfirmed   ConditionCode = "history_unconfirmed"
	codeStoreUnreadable      ConditionCode = "store_unreadable"
	codeAPIClosed            ConditionCode = "api_closed"
	codeStoreEndUnknown      ConditionCode = sqlitestore.CondUnknown
	codeStoreFull            ConditionCode = sqlitestore.CondFull
	codeStoreNearFull        ConditionCode = sqlitestore.CondNearFull
	codeStoreDiskLow         ConditionCode = sqlitestore.CondDiskLow
	codeStoreLogLong         ConditionCode = sqlitestore.CondLogLong
	codeStoreFailing         ConditionCode = sqlitestore.CondFailing
	codeStoreDamaged         ConditionCode = sqlitestore.CondDamaged
	codeBackupFolderGone     ConditionCode = backup.CondFolderGone
	codeBackupFailed         ConditionCode = backup.CondFailed
	codeBackupLate           ConditionCode = backup.CondLate
	codeBackupOldStay        ConditionCode = backup.CondOldStay
	codeRootExpiring         ConditionCode = "tls_root_expiring"
	codeReissueFailed        ConditionCode = "tls_reissue_failed"
	codeLeafUnwritten        ConditionCode = "tls_leaf_file_unwritten"
	codeCandidateRootInvalid ConditionCode = "tls_candidate_root_invalid"
	codeFilesFailing         ConditionCode = "tls_files_failing"
	codeFilesExpiring        ConditionCode = "tls_files_expiring"
)

// What an id names.
const (
	subjectHost       = "host"
	subjectProfile    = "profile"
	subjectConnection = "connection"
	subjectAccount    = "account"
	subjectPlace      = "place"
	subjectName       = "name"
	subjectRepository = "repository"
	subjectFile       = "file"
)

// The facts.
const (
	factReason      = "reason"
	factWaiting     = "waiting_count"
	factFaults      = "fault_count"
	factFields      = "field_count"
	factRights      = "rights"
	factState       = "state"
	factKind        = "kind"
	factNumber      = "number"
	factReadAt      = "read_at"
	factNotAfter    = "not_after_at"
	factRunner      = "runner"
	factFingerprint = "root_fingerprint"
	factInUse       = "in_use_bytes"
	factMax         = "max_bytes"
	factFree        = "free_bytes"
	factFile        = "file"
	factLog         = "log_bytes"
	factGoodAt      = "last_good_at"
	factLimits      = "limits"
)

// The reasons of codeProfileNotReady beside a host's own.
const (
	reasonNoHost      = "no_host"
	reasonNoHostReady = "no_host_ready"
	reasonTooLarge    = "too_large"
)

func code(name ConditionCode, subject string, level health.Level, meaning string, facts ...health.FactSpec) health.Code {
	return health.Code{Name: string(name), Subject: subject, Level: level, Meaning: meaning, Facts: facts}
}

func text(name, meaning string) health.FactSpec {
	return health.FactSpec{Name: name, Kind: health.FactText, Meaning: meaning}
}

func number(name, meaning string) health.FactSpec {
	return health.FactSpec{Name: name, Kind: health.FactNumber, Meaning: meaning}
}

func reading(f health.FactSpec) health.FactSpec {
	f.Reading = true
	return f
}

// urgent is c for every screen: nothing works until somebody acts.
func urgent(c health.Code) health.Code {
	c.Urgent = true
	return c
}

// codeDataReach is the one that all apps have for a folder that others can get at.
var codeDataReach = health.DataReachWide()

// goodAt is the fact of each code about the backups.
var goodAt = health.FactSpec{Name: factGoodAt, Kind: health.FactInstant, Optional: true, Meaning: "When the last good backup of the file was made that has waited longest. Absent where there is none."}

// Codes is the closed list of what can be wrong.
var Codes = slices.Concat(health.Codes{
	code(codeHostDisconnected, subjectHost, health.LevelProblem, "A machine that should take jobs is not connected."),
	code(codeHostTestFailed, subjectHost, health.LevelProblem, "The last test of a machine found that its jobs could reach what they must not, or did not end, so the machine takes no job.",
		health.FactSpec{Name: factReason, Kind: health.FactText, Values: pool.CheckFailures, Meaning: "How it failed. hosts.get has the checks that did not pass."}),
	code(codeHostStopped, subjectHost, health.LevelProblem, "The settings of a machine break a rule of its network, or this version cannot read all of them, so it takes no job until somebody saves it.",
		number(factFaults, "How many fields it is about.")),
	code(codeHostSettings, subjectHost, health.LevelProblem, "A machine does not run by its settings, so it takes no job.",
		health.FactSpec{Name: factReason, Kind: health.FactText, Values: []string{"section_refused", "egress_change_failed"}, Meaning: "It refuses them, or they failed to apply and it tries again by itself."}),
	code(codeHostWaits, subjectHost, health.LevelWarning, "A change of a machine's network waits for the end of the jobs that run there. Until then the machine takes no new one.",
		reading(number(factWaiting, "How many jobs it waits for."))),
	code(codeHostRoom, subjectHost, health.LevelProblem, "The room set for a machine's jobs is more than the machine has, so it takes no job."),
	code(codeHostMemory, subjectHost, health.LevelProblem, "The container of manade on a machine has no limit on its memory, so nobody knows how much its jobs may have, and it takes none. Its start file needs mem_limit."),
	code(codeHostLimits, subjectHost, health.LevelWarning, "The kernel of a machine does not hold a job to every limit, so one job can take what the others need.",
		text(factLimits, "The limits that it does not enforce, with a space between two: pids, the number of processes, or swap.")),
	code(codeHostCertificate, subjectHost, health.LevelProblem, "A machine could not renew its certificate. Once it has ended the machine needs a new join code.",
		health.FactSpec{Name: factNotAfter, Kind: health.FactInstant, Meaning: "When the certificate ends."}),
	code(codeHostListenerDown, "", health.LevelProblem, "Machines on other computers cannot connect, since the listener for them is closed. The log says why."),
	code(codeProfileStopped, subjectProfile, health.LevelProblem, "The settings of a kind of job break a rule that protects something, so its jobs run nowhere until somebody saves it.",
		number(factFaults, "How many fields break a rule. profiles.get names them.")),
	code(codeProfileNotReady, subjectProfile, health.LevelProblem, "No machine can start a job of a kind that repositories use.",
		text(factReason, "no_host where it names none, other_architecture where none has the processor that it needs, too_large where none has the room that one job needs, no_host_ready where none of them takes jobs, else a code for what the first of them waits for.")),
	code(codeRunnerOutdated, subjectProfile, health.LevelWarning, "GitHub has set the day from which it sends no more jobs to the version of its runner in the image of a kind of job, and that is past or less than 49 days away. A newer image is needed.",
		text(factRunner, "The version in the image."),
		health.FactSpec{Name: factNotAfter, Kind: health.FactInstant, Meaning: "When GitHub sends it no more jobs."}),
	urgent(code(codeNoConnection, "", health.LevelProblem, "There is no key for GitHub, so no job runs.")),
	code(codeConnectionUnusable, subjectConnection, health.LevelProblem, "GitHub does not take a key any more, the key's text is lost, or a proxy or a certificate on the way to GitHub refuses the connection. None of its accounts is served until somebody repairs that.",
		text(factReason, "A code for what is wrong, as connections.get has it.")),
	code(codeConnectionUnused, subjectConnection, health.LevelWarning, "A key serves no account.",
		health.FactSpec{Name: factReason, Kind: health.FactText, Values: accounts.UnusedProblems, Meaning: "It reaches none, or each one that it reaches has another key. connections.take_account gives it one of those."}),
	code(codeConnectionUnread, subjectConnection, health.LevelWarning, "The last look at what a key reaches at GitHub did not get through, so a new repository or a changed right is not known yet. manade works on with what it knew before, and looks again every ten minutes.",
		text(factReason, "A code for what kept it, such as rate_limited. The log has the answer of GitHub.")),
	code(codeAccountUnreadable, subjectAccount, health.LevelProblem, "A key does not reach an account at GitHub that it serves.",
		text(factReason, "A code for what is wrong, as connections.get has it.")),
	code(codeAccountNoKey, subjectAccount, health.LevelProblem, "An account at GitHub has repositories that are served, and no key serves it any more. A key that reaches it takes it over by itself, or by connections.take_account."),
	code(codeQueueUnread, subjectRepository, health.LevelProblem, "The waiting jobs of a repository could not be read for more than five minutes, so manade starts nothing new for it.",
		health.FactSpec{Name: factReadAt, Kind: health.FactInstant, Optional: true, Meaning: "When they were last read whole. Absent where they never were."}),
	code(codeAccountRightsMissing, subjectAccount, health.LevelWarning, "A GitHub App lacks rights at an account that manade needs there.",
		text(factRights, "The rights as GitHub writes them, with a space between two.")),
	code(codePlaceNotServed, subjectPlace, health.LevelProblem, "A repository or an organization gets no runner. The id is repository:<GitHub's number> or organization:<GitHub's number>:<kind of job>.",
		text(factReason, "A code for what stands in the way, the detail of a job that waits for scope_not_served.")),
	code(codeNameTaken, subjectName, health.LevelProblem, "Something that manade did not make has the name of a kind of job at GitHub, so jobs of that kind wait there. The id is repository:<GitHub's number>:<kind of job> or organization:<GitHub's number>:<kind of job>. connections.take_over has manade work with it, if it is yours.",
		health.FactSpec{Name: factKind, Kind: health.FactText, Values: []string{"scale_set", "runner_group"}, Meaning: "What it is."},
		text(factNumber, "GitHub's number of it.")),
	code(codeRunnerVariableNotSet, subjectRepository, health.LevelWarning, "The runner variable of a repository is not what it should be, so jobs that name no kind go to GitHub's runners or to none.",
		health.FactSpec{Name: factState, Kind: health.FactText, Values: []string{"names_no_profile", "forbidden", "failed"}, Meaning: "Somebody has set it to a kind that the repository may not use, the key may not write it, or the writing failed."}),
	code(codeJobsUnmatched, subjectRepository, health.LevelWarning, "Jobs of a repository have waited for more than ten minutes for a kind of job that there is not, or that may not serve it. jobs.list names them.",
		reading(number(factWaiting, "How many jobs."))),
	urgent(code(codeSettingsUnconfirmed, "", health.LevelProblem, "Nobody has confirmed the settings since a backup was brought back or since a version began with other ones. Until then manade starts no job, changes nothing at GitHub and deletes no finished job. Running jobs end as usual. Look at the settings, and call settings.confirm.")),
	code(codeHistoryUnconfirmed, "", health.LevelWarning, "This version would keep finished jobs or the journal for another time than somebody has seen, so manade deletes none of them for now. Look at the settings of the history, and call settings.confirm."),
	code(codeSettingsUnreadable, "", health.LevelProblem, "This version cannot read some of the settings. What they belong to is stopped until somebody saves it.",
		number(factFields, "How many fields.")),
	urgent(code(codeAPIClosed, "", health.LevelProblem, "Nobody can sign in and no key works, since the file of the accounts, its key or the certificates did not open at the start. The jobs run on. The log says which one to repair before manade is started anew. Only the metric has this, since the API cannot answer then.")),
	urgent(code(codeStoreUnreadable, "", health.LevelProblem, "The store cannot be read, so nobody knows what else is wrong. The log says why. Only the metric has this, since the API cannot answer then.")),
	urgent(code(codeStoreEndUnknown, subjectFile, health.LevelProblem, "Nobody knows how a save ended, so manade starts anew.")),
	urgent(code(codeStoreFailing, subjectFile, health.LevelProblem, "The disk has refused every save in a file of the store for two minutes or longer. The log says why.")),
	urgent(code(codeStoreDamaged, subjectFile, health.LevelProblem, "The nightly check found damage in a file of the store. Bring back a backup from before it: a damaged file makes no new one, and the good ones stay.")),
	urgent(code(codeStoreFull, subjectFile, health.LevelProblem, "A file of the store has reached its limit and takes no more.",
		reading(number(factInUse, "What the file holds.")), number(factMax, "The limit."))),
	code(codeStoreNearFull, subjectFile, health.LevelWarning, "A file of the store holds more than four fifths of its limit.",
		reading(number(factInUse, "What the file holds.")), number(factMax, "The limit.")),
	code(codeStoreDiskLow, subjectFile, health.LevelWarning, "The disk has less room than a file of the store is large, so an update or a backup may not fit.",
		reading(number(factFree, "The room left on the disk."))),
	code(codeStoreLogLong, subjectFile, health.LevelWarning, "The log of a file of the store does not get shorter: a read stays open, or the disk is slow.",
		reading(number(factLog, "How long the log is."))),
	code(codeBackupFolderGone, "", health.LevelProblem, "The folder chosen for the backups was not there at the last try, so none is made. A share that is not mounted is the usual reason.", goodAt),
	code(codeBackupFailed, "", health.LevelWarning, "The last backup of the store has failed. It is tried again every quarter of an hour, and the log says why.", goodAt),
	code(codeBackupLate, "", health.LevelProblem, "The nightly backup of the store is two hours late.", goodAt),
	code(codeBackupOldStay, "", health.LevelWarning, "A backup that is too old could not be deleted, so the folder grows. The log says why.", goodAt),
	codeDataReach,
}, httpserver.ConditionCodes())
