# Monitoring and alerts

This page says how you learn that something is wrong with manade, and what to do then. It is for everybody who runs manade, with or without Prometheus.

manade gives each problem a code, such as `host_disconnected`. The codes are in the API, on the metrics page and in the alerts, and [What each code means](#what-each-code-means) lists them.

This page says "machine" for a computer that runs your jobs. The app calls it a runner, and the codes, labels and calls say `host`. A kind of job is what a workflow names in `runs-on`. The labels and calls say `profile`.

## What you get

| You run | You get | You set up |
| --- | --- | --- |
| Prometheus, Mimir or VictoriaMetrics, with Alertmanager | 14 alerts, `up` and graphs | A scrape job named `manade`, `alerts/promql.yaml` |
| Loki and Alertmanager, no metric store | The same 14 alerts, and the log lines to search | `alerts/logql.yaml`. See [If you collect only logs](#if-you-collect-only-logs) |
| Grafana-managed alerting only | The rules imported into Grafana | A data source for Prometheus, the rules |
| Docker or Unraid only | Docker health, and the codes from the API | An uptime prober on `/healthz`, or something that watches Docker health |

Without alerts, ask [`status.get`](api-reference.md#get-apistatus-statusget) for the codes that hold now. An empty list means that all is well.

## What each code means

Find the code from the alert or from `status.get`. The `id` beside it says which thing it is about. `status.get` also has the facts, such as a reason or a date, and since when the code holds.

A code is a problem or a warning. The tables mark each warning.

### Machines

The `id` is the name of the machine. [Machines](machines.md) explains the setup, and `docker logs manade-host` shows a machine's own log.

| Code | What it means | What to do |
| --- | --- | --- |
| `host_disconnected` | A machine that should take jobs is not connected | Start its container. If it runs, read its log for `link.controlplane`, `host.link` and `host.join` |
| `host_test_failed` | The last test found that jobs could reach what they must not, or it did not end. The machine takes no job | Read `not_passed` in [`hosts.get`](api-reference.md#get-apihostsname-hostsget), then ask for a new test with [`hosts.test`](api-reference.md#post-apihostsnametest-hoststest) |
| `host_stopped` | Its settings break a rule of its network, or this version cannot read all of them | Correct the settings and save them with [`hosts.save`](api-reference.md#put-apihostsname-hostssave) |
| `host_settings_not_applied` | The machine refuses its settings, or could not apply them. It takes no job | With the reason `section_refused`, correct what `refused` names in `hosts.get`. With `egress_change_failed` the machine tries again by itself, and its log says what failed |
| `host_waits_for_jobs` (warning) | A change of its network waits until its running jobs end. It takes no new job meanwhile | Wait, or end these jobs with [`hosts.apply_now`](api-reference.md#post-apihostsnameapply-now-hostsapply_now) |
| `host_room_too_large` | The room set for its jobs is more than the machine has | Set less room, or raise `mem_limit` in its start file |
| `host_without_memory_limit` | Its container has no memory limit, so it takes no job | Add `mem_limit` to its start file and start it again |
| `host_limits_not_enforced` (warning) | Its kernel does not limit the processes (`pids`) or the swap of a job. One job can take what the others need | Give this machine only jobs that you trust, or use a machine whose kernel has these limits |
| `host_certificate_not_renewed` | It could not renew the certificate that it connects with. It tries again once a day | Read `host.certificate.renew_failed` in its log. Once the certificate has ended, make a new code with [`hosts.join`](api-reference.md#post-apihostsnamejoin-hostsjoin) |
| `host_listener_down` | Machines on other computers cannot connect. The code has no `id` | Read `enrol.authority.open_failed` in manade's log. Put the key file back at `KEY_PATH` and restart manade |

### Kinds of job

The `id` is the name of the kind of job, or GitHub's number of a repository for `jobs_without_profile`.

| Code | What it means | What to do |
| --- | --- | --- |
| `profile_stopped` | Its settings break a rule that protects your network or a machine. Its jobs run nowhere | Correct the fields that [`profiles.get`](api-reference.md#get-apiprofilesname-profilesget) names, and save |
| `profile_not_ready` | No machine can start a job of this kind | Look up the reason in [Why a machine does not start a job](machines.md#why-a-machine-does-not-start-a-job) |
| `runner_outdated` (warning) | GitHub soon sends no more jobs to the runner version in the image, or has stopped already. The warning comes 49 days before | Look for a newer image with [`profiles.pull`](api-reference.md#post-apiprofilesnamepull-profilespull). Rebuild your own image with a newer runner |
| `jobs_without_profile` (warning) | Jobs have waited over 10 minutes for a kind that does not exist or may not serve the repository | Read the labels in [`jobs.list`](api-reference.md#get-apijobs-jobslist). Correct `runs-on`, add the kind, or give it the repository |
| `jobs_held` | No job starts, since nobody has looked at the settings after a backup was brought back or a file of settings changed whom manade serves. Running jobs go on. The code has no `id` | [Look at the settings](backups.md#look-at-the-settings-afterwards), and say that they are right |
| `settings_invalid` | This version does not take some stored settings, such as after an update. What they belong to is stopped. The `id` is the section, such as `hosts` or `profiles` | Find the lines in the log that begin with `settings.`. Save each thing that they name again |

### GitHub

[Connecting to GitHub](github.md) explains keys, rights and the reasons. The `id` is the name of a key, or GitHub's number of an account or a repository. For `place_not_served` and `name_taken` it begins with `repository:` or `organization:`.

| Code | What it means | What to do |
| --- | --- | --- |
| `no_connection` | manade has no key for GitHub, so no job runs. The code has no `id` | [Connect a key](github.md#make-a-github-app) |
| `connection_unusable` | GitHub does not take a key any more, its text is lost, or a proxy or a certificate on the way to GitHub refuses the connection. manade serves none of its accounts | Look up the reason in [When a key stops working](github.md#when-a-key-stops-working) |
| `connection_unread` (warning) | manade could not ask GitHub what a key reaches, as in an outage. Jobs go on, and manade asks again every 10 minutes | Wait. If the code stays, look up the reason in the same table |
| `connection_unused` (warning) | A key works and serves no account | Look up the reason in the same table |
| `account_unreadable` | A key does not reach an account that it serves | Look up the reason in the same table |
| `account_without_key` | manade serves repositories of an account, and no key serves the account any more | Connect a key that reaches the account. manade then goes on by itself |
| `account_rights_missing` (warning) | A GitHub App lacks rights at an account | Give the App the rights that the fact `rights` names, then accept them for the account at GitHub |
| `queue_unread` | manade could not read the waiting jobs of a repository for over 5 minutes, so it starts nothing new for it | Read `github.queue_read.failed` in the log. Check the right `actions:read`, and whether GitHub has an outage |
| `place_not_served` | A repository or an organization gets no runner | Look up the reason in [When a repository gets no runner](github.md#when-a-repository-gets-no-runner) |
| `name_taken` | A scale set or runner group that manade did not make has the name of a kind of job. Jobs of that kind wait | If it is yours, [take it over](github.md#take-over-scale-sets-from-before). If not, delete it at GitHub or give the kind of job another name |
| `runner_variable_not_set` (warning) | The runner variable of a repository is not what manade wants to set. Jobs that use it go elsewhere or wait | See [The runner variable](github.md#the-runner-variable) |

### Data and backups

The `id` is `manade` for the settings and the history, or `accounts` for the people and API keys. The codes for backups have none.

| Code | What it means | What to do |
| --- | --- | --- |
| `store_unreadable` | A file did not open, or takes no read now. Without `manade` no job starts, and nobody knows what else is wrong, so the codes from before stay beside it. Without `accounts` nobody can sign in. `reason` says why | [Look up the reason](#why-a-file-does-not-open) |
| `store_end_unknown` | manade does not know whether its last save is on the disk. It ends, and Docker starts it again | Nothing, if the code goes away. If it comes back, check the disk |
| `store_gone` | The folder with the data, or a file in it, was deleted or replaced while manade ran. Nothing can be saved. Reading goes on | Bring the disk or the folder back. Saves then go on by themselves |
| `store_saves_failing` | The disk has refused every save for 2 minutes or longer | Free some space, and check that the disk is not read-only |
| `store_damaged` | The nightly check found damage in a file that is open | [Bring back a backup](backups.md#bring-back-a-backup) from before the damage |
| `store_disk_low` (warning) | The disk has less free space than the file is large, or less than 256 MB. An update or a backup may not fit | Free some space on the disk that holds `DATA_DIR` |
| `store_log_long` (warning) | The write log of a file is longer than 64 MB. A read stays open, or the disk is slow | If the code stays, restart manade |
| `backup_folder_gone` | The folder for the backups is not there, so manade makes none | Mount the share again, or choose another folder with [`backups.move`](api-reference.md#post-apibackupsmove-backupsmove) |
| `backup_failed` (alert `ManadeWarning`) | The last backup failed. manade tries a nightly one again after 15 minutes | Read `backup.failed` in the log |
| `backup_late` | The nightly backup is 2 hours late | Read the lines in the log that begin with `backup.`, and check the folder |
| `backup_old_stay` (warning) | manade could not delete an old backup, so the folder grows | Let manade delete files in the folder, or delete the old ones yourself |
| `settings_unconfirmed` (warning) | Nobody has looked at the settings since they changed without a person, such as by a backup, a file or a new version. What waits stands in `effects`: `deletes` for the history and the backups, `starts` for new jobs. The code has no `id` | [Look at the settings](backups.md#look-at-the-settings-afterwards), and say that they are right |
| `data_reach_wide` (warning) | Every user of the computer can get at a folder, or manade cannot tell. The `id` is `data:folder`, `store:folder` or `backups:folder` | Take the rights of all other users off that folder |

manade sets no size limit for its data, so `store_limit_near` and `store_limit_reached` do not occur.

#### Why a file does not open

This is the `reason` of `store_unreadable`. Restart manade after the repair.

| Reason | What to do |
| --- | --- |
| `damaged` | [Bring back a backup](backups.md#if-the-data-of-today-is-damaged) |
| `missing` | Put the file back in its place, or bring back a backup |
| `log_alone` | Put back the very file that was there. Its log beside it can have the newest data, and an older copy does not fit. If the file is lost, move the log elsewhere first, then bring back a backup |
| `log_missing` | Put back the very log that was there, never an older one. If you do not have it, bring back a backup |
| `newer` | Start the newer version of manade that wrote the file. A backup does not help |
| `copied` | The file was copied from elsewhere. Read `help` in the log line `store.files.open_failed`, which names the command that accepts it |
| `next_start` | Restart manade |
| `no_access` | Give the file to the user that manade runs as |
| `full` | Free some space on the disk. Every row is still there, so a backup does not help |
| `read_only` | Let manade write in its folder |
| `other` | Read `store.files.open_failed` in the log |

### Sign-in and certificates

These codes have no `id`.

| Code | What it means | What to do |
| --- | --- | --- |
| `api_closed` | Nobody can sign in and no API key works. The jobs go on, if `store_unreadable` is not there too. Each call of the API says what helps | Read `signin.accounts.open_failed` or `api.certificates.open_failed` in the log. Repair what the line names, then restart manade |
| `key_file_missing` | The key file is gone, so manade cannot open its secrets. No job starts, and a code of your authenticator app does not count. API keys and passkeys work. `path` says where the file belongs | Stop manade, put the file back and start manade again. If it is lost, see [If the key file is lost](backups.md#if-the-key-file-is-lost) |
| `key_file_foreign` | The key file is that of another installation. The rest is the same | Stop manade, put the right file in its place and start manade again |
| `key_file_older` | The key file is a copy from before you made a new one with `admin new-key`. The rest is the same as for `key_file_missing`. `later_key_at` says since when manade needs the newer file | Stop manade, put the newer file in its place and start manade again. To go on with the older one, run `docker exec manade /manade admin new-key` and restart manade. Then connect again what you connected since, and make a new join code for each machine on another computer |
| `key_file_unusable` | The key file is there, and manade cannot read a key out of it. `reason` is `damaged`, `wrong_owner`, `no_access` or `other`. The rest is the same as for `key_file_missing` | [Look up the reason](backups.md#if-the-key-file-cannot-be-used) |
| `key_file_gone` | The key file went away while manade runs, or another file is in its place. manade still has the key in memory, so everything goes on, but it takes no new key for GitHub and brings no backup back. A restart loses the key. `path` says where the file belongs | Do not restart manade. Put the right file back. The code then goes away by itself |
| `mail_failing` (warning) | The [mail server](configuration.md#mail) takes no mail, so you get no link for a new password. `reason` says why | Send yourself a mail with [`signin.mail.test`](api-reference.md#post-apisigninmailtest-signinmailtest). Its answer says more |
| `tls_files_failing` | manade cannot use the certificate from [`certificate_path`](configuration.md#reach) | Look whether both files are there and belong together |
| `tls_files_expiring` | That certificate ends soon, and nobody has renewed it | Repair the program that renews it |
| `trusted_proxies_refused` | A stored proxy is no address and no network | Correct [`trusted_proxies`](configuration.md#reach) |
| `trusted_proxies_unverifiable` | manade cannot read the addresses of its own container, so it cannot judge a proxy | Restart manade |
| `tls_root_expiring` (warning) | The certificate that your browsers trust for manade ends in less than 90 days | Stop manade, move the folder `DATA_DIR/tls` away and start it. Then let your devices trust the new `DATA_DIR/tls-public/bundle.pem` |
| `tls_reissue_failed` | manade could not renew its web certificate. It uses the old one and tries again every 10 minutes | If the code stays, restart manade |
| `tls_leaf_file_unwritten` (warning) | manade uses a new web certificate and could not save it | Free some space, and let manade write in `DATA_DIR/tls` |
| `tls_candidate_root_invalid` (warning) | The file `DATA_DIR/tls/root.candidate.pem` is there and cannot be read | Delete that file |

`host_list_refused`, `host_list_empty` and `host_setting_refused` do not occur, since manade checks each name before it is saved.

## Alerting

Load [`alerts/promql.yaml`](../alerts/promql.yaml) into Prometheus, the Mimir ruler or vmalert. [Loading metric alert rules](https://github.com/cplieger/docs/blob/main/docs/monitoring.md#loading-metric-alert-rules) shows how.

| Alert | Fires when | Severity |
| --- | --- | --- |
| `ManadeDown` | The scrape fails or finds no target for 5 minutes | critical |
| `ManadeBootStalled` | manade has not finished starting for 30 minutes | critical |
| `ManadeProblem` | A code that is a problem holds for 10 minutes | critical |
| `ManadeWarning` | A code that is a warning holds for 1 hour | warning |
| `ManadePollStalled` | The last good question to GitHub for a kind of job is over 5 minutes old, for 5 minutes | critical |
| `ManadeQueueReadsStale` | A reading of a repository's waiting jobs is over 5 minutes late, for 10 minutes | critical |
| `ManadeRunnerStartsFailing` | Every start of a kind of job on a machine failed in the last 15 minutes | critical |
| `ManadeAssignedNotStarted` | A job that GitHub gave manade has had no runner for 10 minutes, and no other job of its kind ended there | critical |
| `ManadeQueueBackedUp` | The oldest job has waited over 30 minutes for a place | warning |
| `ManadeRunnerOOMKilled` | A job reached its memory limit in the last hour | warning |
| `ManadeReconcileStalled` | manade has not looked after a machine for about 5 minutes | warning |
| `ManadeHousekeepingStalled` | manade has not finished cleaning its history for over 3 hours | warning |
| `ManadeImageStale` | A machine's check of an image is over 2 days late, or none was good yet, for 1 hour | warning |
| `ManadeErrorsLogged` | manade wrote a line at `ERROR` in the last 15 minutes that no other alert tells | warning |

`ManadeProblem` and `ManadeWarning` carry the code and the `id`. Two codes have no alert of their own. `host_waits_for_jobs` ends by itself, and `ManadeQueueReadsStale` covers `queue_unread`.

For the other alerts:

- `ManadeDown`: start the container, or name your scrape job `manade`.
- `ManadeBootStalled`: read manade's log. The line `store.files.open_failed` says in `help` what to do.
- `ManadePollStalled`: look for `github.session.create_failed` and `github.poll.failed` in the log. If GitHub works, restart manade. Running jobs go on.
- `ManadeRunnerStartsFailing` and `ManadeAssignedNotStarted`: look for `pool.runner.start_failed` and `pool.runner.register_failed` in the log. If the runners start and then break before they have a job, [`hosts.broken`](api-reference.md#get-apihostsnamebroken-hostsbroken) lists the last 20 of a machine, each with its log and the diagnostics of GitHub's runner.
- `ManadeQueueBackedUp`: `jobs.list` says what each job waits for. Give the machines more room, add a machine, or stop a job that hangs.
- `ManadeRunnerOOMKilled`: give the kind of job more memory.
- `ManadeReconcileStalled` and `ManadeHousekeepingStalled`: read the log, then restart manade.
- `ManadeImageStale`: `profiles.get` says what each machine has against the image.
- `ManadeErrorsLogged`: search the log for the name in the label `event`. The line says what failed. `other` stands for a line that has no name. It does not tell you that manade restarts again and again. For that, take the alert `ContainerRestarting` of the [rules for every container](https://github.com/cplieger/docs/blob/main/docs/monitoring.md#container-rules).

Thresholds and the `severity` labels are starting points.

### If you collect only logs

The rules find the log of manade by the label `service_name="manade"`. If Alloy collects your logs, this rule in its `discovery.relabel` block sets it from the title of the image, and changes no other container:

```alloy
rule {
  source_labels = ["__meta_docker_container_label_org_opencontainers_image_title"]
  regex         = "(manade)"
  target_label  = "service_name"
}
```

If your collector gives manade another label, change it in the file.

Then load [`alerts/logql.yaml`](../alerts/logql.yaml) into Loki's ruler in place of the file above. It has the same alerts under the same names, so load only one of the two. Two things have to be so:

- manade logs at `info`, as it does at first. The rules read a line with its figures every 2.5 minutes, `controlplane.figures.measured`.
- One manade writes under that label.

The rules read both forms of the log. They do not say which machine, repository or kind of job it is. The log around that time does.

## Metrics

manade serves `/metrics` on port 29261, or on the address in `OPS_LISTEN_ADDR`. The page has no login. The example start file opens the port for the same computer only.

Your scraper calls manade by an IP address, by `localhost` or by a name in [`monitoring_names`](configuration.md#reach). manade refuses any other name with 403. [Reaching an app's metrics page](https://github.com/cplieger/docs/blob/main/docs/monitoring.md#reaching-an-apps-metrics-page) shows how to scrape it.

The label `scope` is a repository as `owner/name`, or an organization. Each series has a help text on the page. These are the ones to begin with:

| Series | Type | Labels | Meaning |
| --- | --- | --- | --- |
| `manade_condition` | gauge | `code`, `id` | `1` while the code holds |
| `manade_booting` | gauge | | `1` until manade has finished starting |
| `manade_host_connected` | gauge | `host` | `1` while the machine is connected |
| `manade_host_serving` | gauge | `host` | `1` while the machine takes new jobs |
| `manade_scope_serving` | gauge | `scope` | `1` while manade serves the repository or organization |
| `manade_jobs_waiting` | gauge | `scope`, `profile`, `reason` | Waiting jobs, by why they wait |
| `manade_queue_head_wait_seconds` | gauge | | How long the oldest job has waited for a place |
| `manade_runners` | gauge | `host`, `scope`, `profile`, `state` | Runners now: `starting`, `idle` or `busy` |
| `manade_capacity_memory_bytes`, `manade_reserved_memory_bytes` | gauge | `host` | The memory for jobs, and what jobs have of it |
| `manade_capacity_cpus`, `manade_reserved_cpus` | gauge | `host` | The same for processors |
| `manade_runner_starts_total` | counter | `host`, `scope`, `profile`, `result` | Starts: `ok` or `error` |
| `manade_runner_exits_total` | counter | `host`, `scope`, `profile`, `reason` | How runners ended, such as `completed`, `failed` or `oom` |
| `manade_job_queue_seconds` | histogram | `profile` | How long jobs waited for a runner |
| `manade_job_duration_seconds` | histogram | `profile`, `result` | How long jobs ran |
| `manade_github_errors_total` | counter | `op` | Failed calls to GitHub |
| `manade_errors_logged_total` | counter | `event` | Lines at `ERROR` in manade's log, by their name |
| `manade_http_requests_total` | counter | `method`, `route`, `code`, `refusal` | Calls to the API. `refusal` is why a port let one not through |
| `manade_http_request_duration_seconds` | histogram | | How long a call took, without those that a page keeps open |
| `manade_host_data_free_bytes` | gauge | `host` | Free space for images and jobs on the machine |
| `manade_store_size_bytes`, `manade_store_free_bytes` | gauge | | The size of manade's data, and the free space on its disk |

The page also carries the Go runtime and process families (`go_*`, `process_*`).

## Logs

manade and each machine write one JSON object a line to standard error, in UTC. `docker logs manade` shows them. `msg` is a name such as `pool.host.ready`, and `detail` says in words what it means. The level is `info` at first. Change it for manade with [`settings.log.save`](api-reference.md#put-apisettingslog-settingslogsave), where you can also choose lines of `name=value` in place of JSON. For a machine, set `LOG_LEVEL` and `LOG_FORMAT=text` in its start file.

Each line about a request names the address it came from, in `client_ip`. Behind a proxy that you have [named](configuration.md#reach), it is the address of the visitor.

Search the log for the names on this page, or for `"level":"ERROR"`.

## Knowing the app is alive

| Route | Method | Port | Login | Answers |
| --- | --- | --- | --- | --- |
| `/healthz` | `GET`, `HEAD` | 29261, or `OPS_LISTEN_ADDR` | none, `monitoring_names` applies | `200 {"status":"ok"}`, or `503 {"status":"unhealthy","reasons":[...]}` |
| `/readyz` | `GET`, `HEAD` | the same | the same | the same |
| `/metrics` | `GET`, `HEAD` | the same | the same | Prometheus text format |

`/healthz` says whether manade itself works. It answers 503 in these cases:

- manade is starting or stopping.
- A file of its data cannot be opened.
- It cannot save: the disk is full or broken, or the folder with its data is gone.
- It could not write a backup into the folder for backups.
- The [key file](backups.md#if-the-key-file-is-lost) is missing at the start, or it is the wrong one.
- One of its loops hangs.

manade keeps running in all of these cases, so you can look at it and repair it. A machine or GitHub that does not answer, or a key that GitHub refuses, never makes it unhealthy. Each reason is a sentence. If manade has a code for it, the code comes first, as in `store_gone: The file is no longer in its place`.

`/readyz` says whether people and machines can use manade. It also fails while nobody can sign in or other computers cannot connect.

Docker checks manade every 30 seconds with `manade control-plane health`, which reads `/healthz`. It checks a machine with `manade host health`, which passes while the machine's firewall rules and its Docker work. A machine that waits for its first settings is unhealthy. Docker marks a container unhealthy after 3 failures. It tells nobody and does not restart the container.

Traefik's Docker provider sends nobody to a container that is unhealthy. While manade is red, open it by its own port `29260` to see what is wrong.

To check from outside, call `/healthz` every 60 seconds with a timeout of 5 seconds. Pass on status 200 only, and alert after 3 failures.
