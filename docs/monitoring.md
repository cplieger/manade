# Monitoring and alerts

This page lists the metrics that manade serves, the alert rules that ship with it, what each of its warnings means, and how you learn that manade stopped. It is for people who run Prometheus or a store like it, and for those who run only Docker.

`GET /api/status` says what is wrong now, each with a code. The metrics page has the same codes, so an alert and the answer of the API never disagree.

## What you get

| You run | You get | You set up |
| --- | --- | --- |
| Prometheus, Mimir or VictoriaMetrics, with Alertmanager | Thirteen alerts, `up` | A scrape job named `manade`, `alerts/promql.yaml` |
| Loki and Alertmanager, no metric store | No alerts: manade needs a metric store | An uptime prober on `/healthz` |
| Grafana-managed alerting only | The rules imported into Grafana | A data source, the rules |
| Docker or Unraid only | `GET /api/status`, Docker health | An uptime prober on `/healthz`, or something that watches Docker health |

## Metrics

The control plane serves `/metrics` on its ops port, `29261` unless `OPS_LISTEN_ADDR` says otherwise. The page has no login, so keep the port on your network. Add the name by which your scraper calls manade to `ALLOWED_HOSTS`. An address in numbers passes without it. [Reaching an app's metrics page](https://github.com/cplieger/docs/blob/main/docs/monitoring.md#reaching-an-apps-metrics-page) shows how to scrape it. The machines serve no page of their own: the control plane tells what they report.

The labels `scope`, `profile` and `host` carry names: a repository as `owner/name` or an organization, a kind of job, and a machine. `id` carries a number of GitHub or a name from your settings. No job and no runner is ever a label. The page also carries the Go runtime and process families (`go_*`, `process_*`) under the names of Go's official Prometheus client.

| Series | Type | Labels | Meaning |
| --- | --- | --- | --- |
| `manade_booting` | gauge |  | 1 until the first pool generation's boot pass has run |
| `manade_build_info` | gauge | `version` | The control plane's build version |
| `manade_capacity_cpus` | gauge | `host` | The CPUs the pool funds on the host |
| `manade_capacity_disk_bytes` | gauge | `host` | The disk the pool funds on the host, where its capacity sets one |
| `manade_capacity_memory_bytes` | gauge | `host` | The memory the pool funds on the host |
| `manade_condition` | gauge | `code`, `id` | 1 while manade has the problem or warning code with the thing id. GET /api/status/codes/all says what a code means, and what its id is |
| `manade_enrolments_refused_total` | counter | `reason` | Enrolments the control plane refused, by reason; rate_limited is an address that failed ten times in a minute |
| `manade_generation_applied_timestamp_seconds` | gauge |  | When the control plane last built a pool generation from the settings, 0 before the first |
| `manade_github_errors_total` | counter | `op` | Failed GitHub calls by operation |
| `manade_host_accepting` | gauge | `host` | 1 unless the host is drained |
| `manade_host_admissible_memory_bytes` | gauge | `host` | The most the host's capacity memory may be: its memory limit less its reserve |
| `manade_host_build_info` | gauge | `host`, `version` | The connected host's build version |
| `manade_host_connected` | gauge | `host` | 1 while the host has an open connection |
| `manade_host_data_free_bytes` | gauge | `host` | Free space on the host's data root |
| `manade_host_egress_open` | gauge | `host` | 1 for a host whose egress is open |
| `manade_host_egress_proved_timestamp_seconds` | gauge | `host` | When the passing probe of the host's running policy passed, 0 while none holds |
| `manade_host_github_addresses` | gauge | `host`, `family` | GitHub addresses the internet: false host holds, by family |
| `manade_host_github_addresses_refused_total` | counter | `host`, `family` | GitHub addresses the internet: false host refused to add to a full set, by family |
| `manade_host_github_domains_timestamp_seconds` | gauge | `host` | When the internet: false host's GitHub domain list was read |
| `manade_host_image_check_deadline_timestamp_seconds` | gauge | `host`, `profile` | When the host's next good check of the profile's image is due, 0 before the first |
| `manade_host_image_checked_timestamp_seconds` | gauge | `host`, `profile` | The host's last good check of the profile's image, 0 before the first |
| `manade_host_ipv6_prefix_learned` | gauge | `host` | 1 while the IPv6 host knows its machine's /64 |
| `manade_host_link_errors_total` | counter | `host` | Failed calls to a connected host's API and broken event streams |
| `manade_host_oom_kills_total` | counter | `host` | OOM kills in the host's cgroup, its jobs' included |
| `manade_host_own_memory_bytes` | gauge | `host` | The host's own memory, its jobs' left out |
| `manade_host_probe_deadline_timestamp_seconds` | gauge | `host` | The deadline of the host's probe in flight, 0 while none runs |
| `manade_host_probe_failed` | gauge | `host` | 1 while the host's last completed probe of its running policy failed and none passed since |
| `manade_host_probe_result` | gauge | `host`, `check` | 1 for each check the host's last probe passed |
| `manade_host_profile_ready` | gauge | `host`, `profile` | 1 while the host reports the profile ready to start runners |
| `manade_host_rules_restored_total` | counter | `host` | Egress rule sets the host loaded again after finding them changed |
| `manade_host_runner_start_seconds` | histogram | `host`, `call` | The host's daemon call latency in a runner start |
| `manade_host_section_current` | gauge | `host` | 1 while the host runs the section the control plane last delivered |
| `manade_host_section_pending` | gauge | `host`, `kind` | 1 while the host holds a delivered section until its runners end, by what then applies it |
| `manade_host_section_refused` | gauge | `host` | 1 while the host refuses the section last delivered |
| `manade_host_serving` | gauge | `host` | 1 while the host takes new jobs |
| `manade_host_waiting_for_section` | gauge | `host` | 1 while the host has accepted no section and refused none |
| `manade_housekeeping_deadline_timestamp_seconds` | gauge |  | When the housekeeper's next finished run is due, 0 before it runs |
| `manade_job_duration_seconds` | histogram | `profile`, `result` | Time from a job's runner assignment to its end, by result |
| `manade_job_queue_seconds` | histogram | `profile` | Time from a job's queueing to its runner's assignment |
| `manade_jobs_assigned_unstarted` | gauge | `scope`, `profile` | Jobs GitHub assigned that no runner has started |
| `manade_jobs_queued` | gauge | `scope`, `profile` | Queued jobs the last whole read listed |
| `manade_jobs_waiting` | gauge | `profile`, `reason` | Jobs waiting for a runner, by why they wait |
| `manade_poll_last_success_timestamp_seconds` | gauge | `scope`, `profile` | When the last good poll of a scale set that is served ended, 0 before the first |
| `manade_queue_head_wait_seconds` | gauge |  | How long the oldest claim on the queue has waited, 0 with none |
| `manade_queue_read_deadline_timestamp_seconds` | gauge | `scope` | When the next whole read of the queued jobs of a repository that is served is due, 0 before the first |
| `manade_queue_read_last_success_timestamp_seconds` | gauge | `scope` | When the last whole read of the repository scope's queued jobs ended, 0 before the first |
| `manade_reconcile_deadline_timestamp_seconds` | gauge | `host` | When the host's reconcile loop is due to end its next pass, time inside host and GitHub calls left out; 0 before the first |
| `manade_reconcile_last_success_timestamp_seconds` | gauge | `host` | When the host's reconcile loop last ended a pass, 0 before the first |
| `manade_reserved_cpus` | gauge | `host` | The CPUs the host's runners and slots reserve |
| `manade_reserved_disk_bytes` | gauge | `host` | The disk the host's runners and slots reserve, where its capacity sets one |
| `manade_reserved_memory_bytes` | gauge | `host` | The memory the host's runners and slots reserve |
| `manade_rest_reads_total` | counter | `result` | Queued-jobs list reads by result; unchanged is a 304, which costs no primary rate limit |
| `manade_runner_exits_total` | counter | `host`, `scope`, `profile`, `reason` | How runners' records closed, by reason |
| `manade_runner_starts_total` | counter | `host`, `scope`, `profile`, `result` | Runner start attempts by result; a create the host refused or failed is an error |
| `manade_runners` | gauge | `host`, `state` | Runners on the host by state |
| `manade_scale_sets_orphaned` | gauge | `scope` | Scale sets the pool recorded that the current settings would not ensure |
| `manade_scope_serving` | gauge | `scope` | 1 while the scope is served, every profile of an organization |
| `manade_store_free_bytes` | gauge |  | Free space on the volume that holds the control plane's store |
| `manade_store_size_bytes` | gauge |  | The size of the files of the control plane's store |
| `manade_store_write_failures_total` | counter |  | Saves in the files of the control plane's store that the disk refused |

## Alerting

Load [`alerts/promql.yaml`](../alerts/promql.yaml) into Prometheus, the Mimir ruler or vmalert, as [Loading metric alert rules](https://github.com/cplieger/docs/blob/main/docs/monitoring.md#loading-metric-alert-rules) shows.

| Alert | Fires when | Severity |
| --- | --- | --- |
| `ManadeDown` | The scrape fails or finds no target for 5 minutes | critical |
| `ManadeBootStalled` | manade has not finished a start in 30 minutes, in one start or in starts that keep failing | critical |
| `ManadeProblem` | A [problem](#problems) lasts for 10 minutes | critical |
| `ManadeWarning` | A [warning](#warnings) lasts for an hour | warning |
| `ManadePollStalled` | The last good question for the jobs of a scale set is over 5 minutes old for 5 minutes | critical |
| `ManadeQueueReadsStale` | The waiting jobs of a repository were due to be read over 5 minutes ago, for 10 minutes | critical |
| `ManadeRunnerStartsFailing` | Every start of a kind of job on one machine failed in the last 15 minutes, for 5 minutes | critical |
| `ManadeAssignedNotStarted` | A job that GitHub gave manade has no runner for 15 minutes, and no other one of its kind ends there | critical |
| `ManadeQueueBackedUp` | The oldest waiting job has waited over 30 minutes | warning |
| `ManadeRunnerOOMKilled` | A runner reached its memory limit in the last hour | warning |
| `ManadeReconcileStalled` | manade has not looked after a machine in time, for 5 minutes | warning |
| `ManadeHousekeepingStalled` | Old jobs were due to be deleted from the history over an hour ago, for 5 minutes | warning |
| `ManadeImageStale` | A machine had no good look for an image within two days of its time, or none yet, for an hour | warning |

`ManadeProblem` and `ManadeWarning` carry the labels `code` and `id`. The two tables below say what they mean.

`ManadeDown` is the only rule that reads the scrape's `job` label. Name your scrape job `manade`, or change its two `job="manade"` matchers to your job's name. Thresholds, `for:` windows and the `severity` labels are starting points.

### Problems

Jobs run nowhere, or manade cannot repair something by itself, until somebody acts.

| Code | `id` | What is wrong | What to do |
| --- | --- | --- | --- |
| `host_disconnected` | the machine | The machine is not connected | Look whether the machine and its container run and reach the address of the control plane. Pause the machine if it is off on purpose. |
| `host_check_failed` | the machine | The last check found that jobs could reach what they must not, or it did not end | Read `checks` of the machine in `GET /api/hosts/{name}`: each check that did not pass names what a job could reach. Then ask for a new check. |
| `host_stopped` | the machine | Settings of the machine break a rule of its network, or this version cannot read them | Open the machine's settings, repair the fields that are named there, and save. |
| `host_settings_not_applied` | the machine | The machine does not run by its settings | The machine's log says what it refused or what failed. Repair the setting and save, or restart the machine when a rule of the firewall could not be loaded. |
| `host_room_too_large` | the machine | The room for jobs is more than the machine has | Give the machine less room, or its container more memory or processors. |
| `host_certificate_not_renewed` | the machine | The machine could not renew its certificate | The machine's log says why. After the certificate has ended, make a new join code for the machine and start it with that. |
| `host_listener_down` | none | Machines on other computers cannot connect | Read the log for the cause, such as a port that another program uses, and restart the control plane. |
| `profile_stopped` | the kind of job | Settings of the kind break a rule that protects something | Open the kind of job, repair the fields that are named there, and save. |
| `profile_not_ready` | the kind of job | No machine can start a job of the kind | The fact `reason` says what is missing: `no_host` is a kind that names no machine. Otherwise look at the machines that it names. |
| `no_connection` | none | There is no key for GitHub | Add a GitHub App or a token. |
| `connection_unusable` | the key, as in `GET /api/connections` | GitHub does not take the key any more, or its text is lost | Replace the key with a new one from GitHub. |
| `account_unreadable` | GitHub's number of the account | The key does not reach the account | Look at GitHub whether the App is still installed there, or whether the token still reaches the account. |
| `account_without_key` | GitHub's number of the account | No key serves the account any more | Add a key that reaches the account, or have another one take it. |
| `queue_unread` | GitHub's number of the repository | The waiting jobs of the repository could not be read for over 5 minutes | Look at `account_rights_missing` and at GitHub's status page. manade tries again by itself. |
| `place_not_served` | `repository:` or `organization:` with GitHub's number, and the kind of job for an organization | The repository or organization gets no runner | The fact `reason` says why: `public` is a repository that is no longer private, and manade serves none of those. |
| `name_taken` | `repository:` or `organization:` with GitHub's number, and the kind of job | Something that manade did not make has the name at GitHub | If it is a scale set or a runner group of an earlier installation, have manade take it over. Otherwise rename or delete it at GitHub. |
| `settings_unreadable` | none | This version cannot read some of the settings | Open what `GET /api/settings` names, and save it. |
| `store_unreadable` | none | The store cannot be read. Only the metric says so, because the API cannot answer then | The log says why. Look at the disk and at who owns the data folder. |
| `store_saves_failing` | the file of the store | The disk has refused every save for two minutes or longer | The log says why. Look at the disk: whether it is full, broken or read-only. |
| `store_end_unknown` | the file of the store | Nobody knows how a save ended | Nothing: manade starts anew by itself. When it comes back, look at the disk. |
| `store_limit_reached` | the file of the store | The file is full | Keep finished jobs for fewer days, or delete some of them. |
| `backup_folder_gone` | none | The folder chosen for the backups is not there, so none is made | Mount the network drive again, or choose another folder with `POST /api/backups/move`. |
| `backup_late` | none | The nightly backup is over two hours late | `GET /api/backups/state` says what failed last. Make one by hand with `POST /api/backups/make`. |
| `api_closed` | none | Nobody can sign in and no key works, since the file of the accounts, its key or the certificates did not open at the start. The jobs run on. Only the metric says so, because the API cannot answer then | The log says which one to repair. Then restart the control plane. |
| `tls_reissue_failed` | none | The certificate could not be made anew, so the one before is still used | The log says why. Until it is repaired, a new name or address is not in the certificate. |
| `trusted_proxies_refused` | the entry | An entry of the trusted proxies is no address or network, or means everybody | Correct the entry in the settings of the sign-in: an address or a network. |
| `trusted_proxies_unverifiable` | none | The machine's own addresses cannot be read, so a trusted network does not count | Name each proxy by its address in place of a network. |
| `host_list_empty` | none | No valid name is left in the settings of the sign-in, so manade answers only at an address in numbers | Enter the name by which you open manade in the settings of the sign-in. |

`queue_unread` has no part in `ManadeProblem`, because `ManadeQueueReadsStale` tells the same and also sees a read that never ends.

### Warnings

Something is not as it should be, and other jobs still run.

| Code | `id` | What is wrong | What to do |
| --- | --- | --- | --- |
| `host_waits_for_jobs` | the machine | A change of the network waits for the jobs that run there | Nothing: it ends with the jobs. To go on at once, end them with `POST /api/hosts/{name}/apply-now`. |
| `account_rights_missing` | GitHub's number of the account | The App lacks rights at the account | Give the App the rights that the fact `rights` names, and accept them at the account. |
| `runner_variable_not_set` | GitHub's number of the repository | The runner variable of the repository is not what it should be | Set the variable to a kind of job that the repository may use, or let manade write it. |
| `jobs_without_profile` | GitHub's number of the repository | Jobs have waited over 10 minutes for a kind that is not there, or that may not serve the repository | Correct the words after `runs-on` in the workflow, or make a kind of job with that name for the repository. |
| `runner_outdated` | the kind of job | GitHub soon sends no more jobs to the runner in the image of the kind | The fact says on which day. Have the machines look for a newer image with `POST /api/profiles/{name}/pull`. An image of your own you build anew. |
| `backup_failed` | none | The last backup failed. manade tries again in an hour | The log says why. Look at the room on the disk of the backups. |
| `backup_old_stay` | none | A backup that is too old could not be deleted, so the folder grows | Look at who owns the files in the folder of the backups, and delete the old ones by hand. |
| `store_limit_near` | the file of the store | The file holds over four fifths of its limit | Keep finished jobs for fewer days, before the file is full. |
| `store_disk_low` | the file of the store | The disk has less room than the file is large | Make room on the disk that holds the data folder. |
| `store_log_long` | the file of the store | The log of the file does not get shorter | Look whether the disk is slow. A restart shortens the log. |
| `data_reach_wide` | the folder | Every user of the server can get at the data, or nobody can tell | `store:folder` is `sqlite-live` in the data folder: give it the mode 700. `data:folder` is the data folder itself: take the right to write from everybody. `backups:folder` is the folder of the backups: give it the mode 700, or leave it if everybody there may read them. On a share that keeps no modes nobody can tell, so move the data to a disk of the server. |
| `tls_root_expiring` | none | The root certificate ends within 90 days | Make a new root certificate, and give it to the browsers and proxies that trust the old one. |
| `tls_leaf_file_unwritten` | none | The certificate in use could not be written to its file | Look at the disk and at who owns the data folder. |
| `tls_candidate_root_invalid` | none | The file of the new root certificate cannot be read | Make the new root certificate once more. |
| `host_list_refused` | the entry | A public address in the settings of the sign-in is not valid | Correct the public address in the settings of the sign-in. It begins with `https://`. |
| `host_setting_refused` | the entry | An entry of `ALLOWED_HOSTS` is not valid | Correct the entry in `ALLOWED_HOSTS`: a name or an address, without `https://` and without a port. |

`host_waits_for_jobs` is no alert, because it ends by itself.

### When CI stops

A critical alert can mean that no job runs. Until manade is repaired, let the jobs run on GitHub's own runners. A job that takes its runner from the variable moves with one setting: with `runs-on: ${{ vars.MANADE_RUNNER || 'ubuntu-latest' }}`, turn the variable off for the repository in manade, or delete it at GitHub.

## Knowing the app is alive

| Route | Method | Port | Login | Answers |
| --- | --- | --- | --- | --- |
| `/healthz` | `GET`, `HEAD` | the ops port, `29261` by default | none; `ALLOWED_HOSTS` applies | `200 {"status":"ok"}`, or `503 {"status":"unhealthy","reasons":[...]}` |
| `/metrics` | `GET` | the same port | none; keep the port on your network | Prometheus text format |

**What healthy means.** The control plane has finished its start, its store takes saves, and it lets machines connect. Its loops have ended their work in time, and a change of the settings does not hang. It is not shutting down. GitHub being unreachable never makes manade unhealthy: it shows on `/metrics` as `manade_github_errors_total` and as a condition of the repositories that it touches.

**Docker health.** The image of the control plane checks itself every 30 seconds with `manade control-plane health`, and the image of a machine with `manade host health`. A machine is healthy once it runs by its settings, with its firewall loaded and its Docker answering. Docker marks a container unhealthy after 3 failures. Docker's health status notifies nobody on its own, and Docker does not restart an unhealthy container.

**Who is told.**

| You run | A dead control plane | A wedged control plane | A machine that is gone |
| --- | --- | --- | --- |
| Prometheus with these rules | `ManadeDown` | The rules whose name ends in `Stalled` or `Stale`, and `/healthz` turns 503 | `ManadeProblem` with `host_disconnected` |
| Docker or Unraid only | An uptime prober on `/healthz`, or something that watches Docker health | The same | `GET /api/status` |

**Probing from outside.** Check `GET http://<host>:29261/healthz` and pass on status 200 only. Do not match the body. Use a 5-second timeout, check every 60 seconds, alert after 3 failures, and wait 5 minutes after a first start. Address manade by a name in `ALLOWED_HOSTS` or by its address in numbers, or it refuses the request (403). A Kubernetes liveness probe that must ignore readiness uses a `tcpSocket` probe on the port.
