CREATE TABLE accounts(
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
CREATE TABLE ca(
	name text not null primary key check(name = 'pool'),
	created_at integer not null,
	certificate blob not null,
	sealed_key text
) strict;
CREATE TABLE connections(
	key text not null primary key,
	name text not null,
	kind text not null check(kind in ('app', 'token')),
	binding integer not null check(binding > 0),
	sealed_text text,
	problem text not null
) strict, without rowid;
CREATE TABLE early_exits(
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
CREATE TABLE entries( -- the hosts, profiles, repositories and accounts
	path text not null primary key,
	born text not null, -- stays for as long as the entry is there, so one added again has another
	tag text not null, -- new with each save
	was text not null, -- the tag that the last save started from, and its mark
	mark text not null
) strict, without rowid;
CREATE TABLE host_events(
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
CREATE TABLE host_seen(
	host text not null primary key,
	seen text not null check(json_valid(seen))
) strict, without rowid;
CREATE TABLE hosts(
	name text not null primary key,
	key blob,
	enrolled_at integer not null,
	presented_at integer
) strict, without rowid;
CREATE TABLE joins(
	hash blob not null primary key,
	host text not null,
	created_at integer not null,
	expires_at integer not null,
	used_at integer
) strict, without rowid;
CREATE TABLE journal(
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
CREATE TABLE probes(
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
CREATE TABLE reached( -- the accounts a key reaches too, though another serves them
	credential text not null,
	account integer not null,
	name text not null,
	organization integer not null check(organization in (0, 1)),
	missing text not null,
	problem text not null,
	primary key(credential, account)
) strict, without rowid;
CREATE TABLE repositories(
	number integer primary key, -- GitHub's
	account integer not null references accounts(number),
	name text not null,
	private integer not null check(private in (0, 1)),
	archived integer not null check(archived in (0, 1))
) strict;
CREATE TABLE routes(
	repo text not null primary key,
	variable text not null,
	value text not null,
	written_at integer not null
) strict, without rowid;
CREATE TABLE run_evidence(
	run integer primary key references runs(id) on delete cascade,
	stored_at integer not null,
	log text not null,
	archive blob,
	blocked text not null -- the names its host refused, a line each
) strict;
CREATE TABLE runs(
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
CREATE TABLE scale_sets(
	scope text not null,
	profile text not null,
	github_id integer not null, -- 0 for one whose runner group alone is made
	runner_group integer not null, -- 0 for the repository's own
	ensured_at integer not null,
	primary key(scope, profile)
) strict, without rowid;
CREATE TABLE serves(
	repository integer not null,
	account integer not null,
	profile text not null,
	leaving_at integer,
	out_at integer,
	primary key(repository, account, profile)
) strict, without rowid;
CREATE TABLE settings_changes(id integer primary key autoincrement, at int not null, who text not null, section text not null, fields text not null) strict;
CREATE TABLE settings_secrets(section text not null, name text not null, binding int not null, text text, at int not null, primary key(section, name)) strict, without rowid;
CREATE TABLE settings_sections(name text primary key, body text not null, tag text not null, was text not null, mark text not null, who text not null, at int not null, offered text) strict, without rowid;
CREATE TABLE settings_unsaved(one int not null primary key check(one = 1), tag text not null) strict;
CREATE TABLE settingsapi_confirmed(
  effect text not null primary key,
  confirmed_at integer not null,
  confirmed_by text not null,
  seen_at integer not null,
  basis text not null
) strict, without rowid;
CREATE TABLE settingsapi_shorter(
  section text not null primary key,
  saved_at integer not null
, again_at integer not null default 0) strict, without rowid;
CREATE TABLE settingsapi_waits(
  effect text not null primary key,
  since integer not null
) strict, without rowid;
CREATE INDEX host_events_happened on host_events(happened_at);
CREATE INDEX host_events_host on host_events(host, happened_at);
CREATE INDEX journal_done on journal(done_at);
CREATE INDEX probes_ended on probes(ended_at);
CREATE INDEX probes_host on probes(host, ended_at);
CREATE INDEX repositories_account on repositories(account);
CREATE INDEX run_evidence_stored on run_evidence(stored_at);
CREATE INDEX runs_age on runs(coalesce(ended_at, seen_at));
CREATE UNIQUE INDEX runs_job on runs(job_id) where job_id <> '';
CREATE INDEX runs_open on runs(host, runner) where runner <> '' and exit = '';
CREATE UNIQUE INDEX runs_runner on runs(runner) where runner <> '';
CREATE INDEX runs_unfinished on runs(coalesce(queued_at, seen_at), id) where ended_at is null;
