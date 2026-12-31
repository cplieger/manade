package store

import "github.com/cplieger/go/sqlitestore"

// part is manade's own tables of the file. A step that a file has gone
// through is never edited: a change is a new step.
//
// A time is a column "..._at" in whole milliseconds, UTC, NULL where nothing
// happened yet. What a list, a sum or a check asks for is a column of its own;
// what is only read together with its row is JSON. Every number of GitHub is
// github.com's: manade talks to no other server.
var part = sqlitestore.Part{
	Name:  "manade",
	Steps: []sqlitestore.Step{{SQL: tables}},
	// A restore must not bring back a machine that was let go, a join code or
	// what a failed job printed.
	NoBackup: []string{"entries", "reached", "joins", "hosts", "run_evidence", "early_exits", "host_events", "probes", "host_seen"},
	Secret:   []string{"ca.sealed_key", "connections.sealed_text"},
	Sealed:   []string{"ca.sealed_key", "connections.sealed_text"},
	Restored: restored,
	WentBack: wentBack,
}

// A scope and a repository are named by GitHub's numbers (config.Place.Key),
// which a new name does not change.
const tables = `
create table connections(
	key text not null primary key,
	name text not null,
	kind text not null check(kind in ('app', 'token')),
	binding integer not null check(binding > 0),
	sealed_text text,
	problem text not null
) strict, without rowid;

create table accounts(
	number integer primary key, -- GitHub's
	credential text not null, -- of connections, '' where that one is gone
	name text not null,
	organization integer not null check(organization in (0, 1)),
	groups text not null, -- whether runner groups serve an organization, '' for a person
	installation integer not null,
	read_at integer, -- when its last whole reading began
	taken integer not null, -- a number that grows with each account a person hands over, 0 for none
	missing text not null, -- the rights its App lacks there, with a space between
	problem text not null
) strict;

create table entries( -- the hosts, profiles, repositories and accounts
	path text not null primary key,
	born text not null, -- stays for as long as the entry is there, so one added again has another
	tag text not null, -- new with each save
	was text not null, -- the tag that the last save started from, and its mark
	mark text not null
) strict, without rowid;

create table reached( -- the accounts a key reaches too, though another serves them
	credential text not null,
	account integer not null,
	name text not null,
	organization integer not null check(organization in (0, 1)),
	missing text not null,
	problem text not null,
	primary key(credential, account)
) strict, without rowid;

create table repositories(
	number integer primary key, -- GitHub's
	account integer not null references accounts(number),
	name text not null,
	private integer not null check(private in (0, 1)),
	archived integer not null check(archived in (0, 1))
) strict;
create index repositories_account on repositories(account);

create table serves(
	repository integer not null,
	account integer not null,
	profile text not null,
	leaving_at integer,
	out_at integer,
	primary key(repository, account, profile)
) strict, without rowid;

create table scale_sets(
	scope text not null,
	profile text not null,
	github_id integer not null, -- 0 for one whose runner group alone is made
	runner_group integer not null, -- 0 for the repository's own
	ensured_at integer not null,
	primary key(scope, profile)
) strict, without rowid;

create table routes(
	repo text not null primary key,
	variable text not null,
	value text not null,
	written_at integer not null
) strict, without rowid;

create table journal(
	id integer primary key autoincrement,
	done_at integer not null,
	actor_kind text not null,
	actor_id text not null,
	actor_name text not null,
	action text not null,
	subject text not null,
	outcome text not null,
	facts text not null check(json_valid(facts)),
	words text not null -- what a search looks through: the subject and the actor, folded
) strict;
create index journal_done on journal(done_at);

create table runs(
	id integer primary key autoincrement,
	job_id text not null, -- GitHub's of the job, from its assignment to its end
	run_id integer not null,
	scope text not null,
	repository text not null,
	workflow_ref text not null,
	job text not null,
	event text not null,
	profile text not null,
	host text not null,
	runner text not null,
	result text not null,
	result_text text not null,
	exit text not null,
	exit_code integer,
	wait_reason text not null,
	wait_ms integer not null,
	duration_ms integer not null,
	queued_at integer,
	assigned_at integer,
	started_at integer,
	finished_at integer,
	exited_at integer,
	ended_at integer,
	seen_at integer not null,
	cpu_ms integer,
	ran_ms integer,
	peak_memory_bytes integer,
	image text not null, -- the digest of what its runner was made from
	words text not null -- what a search looks through: the repository, the job and the workflow, folded
) strict;
create unique index runs_job on runs(job_id) where job_id <> '';
create unique index runs_runner on runs(runner) where runner <> '';
create index runs_open on runs(host, runner) where runner <> '' and exit = '';
create index runs_age on runs(coalesce(ended_at, seen_at));
create index runs_unfinished on runs(coalesce(queued_at, seen_at), id) where ended_at is null;

create table run_evidence(
	run integer primary key references runs(id) on delete cascade,
	stored_at integer not null,
	log text not null,
	archive blob,
	blocked text not null -- the names its host refused, a line each
) strict;
create index run_evidence_stored on run_evidence(stored_at);

create table early_exits(
	id integer primary key autoincrement,
	runner text not null unique,
	host text not null,
	exited_at integer not null,
	reason text not null,
	exit_code integer,
	cpu_ms integer,
	ran_ms integer,
	peak_memory_bytes integer,
	image text not null,
	log text not null,
	archive blob,
	blocked text not null
) strict;

create table host_events(
	id integer primary key autoincrement,
	host text not null,
	happened_at integer not null,
	kind text not null,
	state text not null,
	detail text not null,
	outcome text not null,
	instance text not null,
	profile text not null,
	image text not null,
	digest text not null,
	count integer not null
) strict;
create index host_events_host on host_events(host, happened_at);
create index host_events_happened on host_events(happened_at);

create table probes(
	id integer primary key autoincrement,
	host text not null,
	ended_at integer not null,
	instance text not null,
	proven integer not null check(proven in (0, 1)),
	unproven text not null,
	code text not null,
	failure text not null,
	checks text not null check(json_valid(checks)),
	dropped integer not null
) strict;
create index probes_host on probes(host, ended_at);
create index probes_ended on probes(ended_at);

create table host_seen(
	host text not null primary key,
	seen text not null check(json_valid(seen))
) strict, without rowid;

create table ca(
	name text not null primary key check(name = 'pool'),
	created_at integer not null,
	certificate blob not null,
	sealed_key text
) strict;

create table joins(
	hash blob not null primary key,
	host text not null,
	created_at integer not null,
	expires_at integer not null,
	used_at integer
) strict, without rowid;

create table hosts(
	name text not null primary key,
	key blob,
	enrolled_at integer not null,
	presented_at integer
) strict, without rowid;
`
