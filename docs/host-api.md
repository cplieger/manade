# The host API

The host API is how the control plane drives a runner host. This page is its contract: what a host implementation must serve and what the control plane's client may rely on. The suite in `internal/hostapi/hostapitest` checks it from both sides: `Run` drives the host behind `hostapi`'s server over the wire and through the control plane's client.

The API names no forge, no account and no repository. A start carries the runner agent's environment as the control plane built it, and the host sets it as given.

## The version and the channel

The API's version is `manade-host/3`; its major moves with every wire change to the host table, which the generated document's Wire-Version tracks. A host dials the control plane and sends `POST /connect` as an HTTP/1.1 upgrade, with `Connection: Upgrade` and `Upgrade: manade-host/3`. It names itself in these headers:

| Header | Value |
| --- | --- |
| `Manade-Host` | The host's name |
| `Manade-Build` | The host's build version |
| `Manade-Instance` | An ID for this run of the host |
| `Manade-Section` | The revision of the section the host last applied, absent before its first |

The control plane answers `101 Switching Protocols` with `Upgrade: manade-host/3`. The connection then carries HTTP/2 with prior knowledge: the host serves the API on it, and the control plane is the client.

A host of another version gets `426 host_version_mismatch` with `Upgrade: manade-host/3` and `Connection: Upgrade`. Its body keeps a shape any version reads: `code`, `message`, `remediation`, `want` (the control plane's version) and `got` (the host's).

Every other refusal before the upgrade, and every answer of `/enrol` and `/renew` but a certificate, is httpwire's error envelope: `code`, `message`, `remediation` and `request_id`, with `retry_after_ms` and a `Retry-After` header when the host should wait:

| Status | Code | When |
| --- | --- | --- |
| 400 | `bad_request` | A header names no valid host, or an enrolment's body is malformed |
| 400 | `request_signature` | An enrolment's certificate request is not signed by the key it names |
| 403 | `name_mismatch` | Over TLS, the upgrade's name differs from the host's certificate, or an enrolment's from its join token |
| 403 | `certificate_required` | Over TLS, the host presented no certificate on a route that needs one |
| 403 | `token_unknown`, `token_expired`, `token_used` | The join token is unknown or cancelled, expired, or already spent |
| 403 | `name_held` | An enrolled host holds the name an enrolment asks for |
| 404 | `not_found` | Nothing is served at the path |
| 405 | `method_not_allowed` | The route takes `POST`, named in `Allow` |
| 409 | `host_name_in_use` | Over the socket, the name belongs to an enrolled host or a pending join |
| 429 | `rate_limited` | Ten enrolments from the address were refused within a minute |
| 503 | `unavailable` | The control plane cannot decide now; the host retries |

A host and a control plane of different versions refuse at the upgrade, so neither ever fails a start on a field the other does not know.

## Error answers

Every route under `/v1` answers an error as httpwire's error envelope, in `application/json`, with the code's status and remediation from manade's catalog:

```json
{"code": "invalid_body", "message": "the request is refused", "remediation": "Fix the request body as the fields describe, then resend it under a new key.", "fields": [{"path": "agent.env[1].name", "code": "duplicate", "message": "AGENT_TOKEN is set twice"}], "request_id": "…"}
```

`message` is one line. `fields` lists a refused start's or section's fields, each at its path. A `not_ready` answer carries its reason in `reason` and what it means now in `message`. The client reads every answer with `httpwire.DecodeEnvelope`.

| Status | Code | Meaning | The client's error |
| --- | --- | --- | --- |
| 400 | `bad_body` | The body is not one JSON value | an error naming the code |
| 400 | `invalid_body` | A field of the body breaks its bound, or the body holds a field the request has not | an error naming each field |
| 400 | `bad_query` | A query parameter breaks its bound | an error naming each field |
| 403 | `profile_refused` | The profile does not list this host, or the host cannot run it | `ErrProfileRefused` |
| 404 | `invalid_path` | The path names no valid runner name | an error naming the code |
| 404 | `unknown_profile` | The host's settings define no such profile | `ErrUnknownProfile` |
| 404 | `unknown_runner` | The host holds no such runner | `ErrUnknownRunner` |
| 409 | `not_ready` | The profile is not ready on this host (the reasons are under "Status") | `*NotReadyError` |
| 409 | `probe_cancelled` | The host's policy changed during the probe run | `ErrProbeCancelled` |
| 413 | `body_too_large` | The body passes the route's limit | an error naming the code |
| 422 | `section_refused` | The host refused the section, each field in `fields` | `*SectionRefusedError` |
| 503 | `waiting_for_section` | The host has had no section yet | `ErrWaitingForSection` |
| 503 | `starting` | The host is bringing its first section up | `ErrStarting` |
| 503 | `applying` | The host is rebuilding its egress for the section before, so deliver again | `ErrApplying` |
| 504 | `probe_timeout` | The probe request passed its deadline | `ErrProbeTimeout` |
| 500 | `internal_error` | Anything else; the host logs the cause | an error naming the code |

## Time bounds

The host cuts each request at its bound, and the client waits 15 seconds longer so that the host's own answer arrives.

| Route | Bound |
| --- | --- |
| `GET /v1/status`, `POST /v1/runners` | 30 seconds |
| `GET /v1/runners`, `GET /v1/runners/{name}/logs`, `PUT /v1/section` | 3 minutes 30 seconds |
| `DELETE /v1/runners/{name}` | 24 minutes 40 seconds: the 10-second stop grace and eight daemon calls of 3 minutes each, plus 30 seconds |
| `POST /v1/probe` | The `probe_deadline_ms` the host's status reports |
| `GET /v1/events` | One hour, then the client reconnects and lists again |

## Starting a runner: `POST /v1/runners`

The body is at most 64 KiB:

```json
{
  "profile": "small",
  "runner_name": "manade-small-0123456789ab",
  "scope": "binding-1",
  "runner_id": 42,
  "agent": {
    "env": [{"name": "ACTIONS_RUNNER_INPUT_JITCONFIG", "value": "…", "secret": true}]
  }
}
```

| Field | Bound |
| --- | --- |
| `profile` | Not empty, a profile of the host's section |
| `runner_name` | A container name Docker accepts: a letter or digit, then letters, digits, `_`, `.` and `-`, at most 64 bytes |
| `scope` | Not empty. The host labels the runner with it and lists it back. |
| `runner_id` | Greater than 0 |
| `agent.env` | 1 to 16 entries |
| `agent.env[i].name` | An uppercase letter or `_`, then uppercase letters, digits and `_`, at most 128 bytes, each name once |
| `agent.env[i].value` | At most 48 KiB |
| `agent.env[i].secret` | A secret value is never logged, listed, sent in an event or a status, and the host's record of the start never holds it |

A body that is not one JSON value is `bad_body`. An unknown field or a broken bound is `invalid_body` with one field error per field. No error message repeats an environment value.

The host checks the profile, then that the profile is ready. It records the runner and answers at once, before any daemon call:

```json
{"instance_id": "a057c65d57ec99da", "runner": {"name": "manade-small-0123456789ab", "profile": "small", "scope": "binding-1", "runner_id": 42, "state": "creating", "limits": {"milli_cpus": 1000, "memory": 536870912}}}
```

The runner's container gets exactly the environment entries given. A repeated start of a runner the host holds answers that runner's record and starts nothing, so the control plane may retry a start whose answer it lost.

## Runner images

A runner image declares its agent in two labels, and the host checks both when it brings the image into service:

| Label | Value |
| --- | --- |
| `manade.agent-diagnostics` | The absolute, clean path of the folder the agent writes its diagnostics to |
| `manade.agent-job-process` | The name of the process the agent runs only while it runs a job, with no `/` |

An image missing either label, or with a malformed value, stays out of service, and its profile reports the failure naming the label.

## Listing runners: `GET /v1/runners`

```json
{"instance_id": "a057c65d57ec99da", "runners": [{"name": "…", "profile": "small", "scope": "binding-1", "runner_id": 42, "state": "running", "started_at": "…", "limits": {…}, "oom_killed": false}]}
```

The list holds every runner the host holds from its start's answer on, read afresh from the daemon. `runners` is an empty array, never `null`, on a host with none. `instance_id` names the run of the host that answered, so a new one means the host restarted.

| State | Meaning |
| --- | --- |
| `creating` | Accepted, its container not created yet |
| `starting` | Created, not running yet |
| `running` | Running |
| `exited` | Ended, with `exit_code`, `exited_at`, `oom_killed` and `usage` |
| `failed` | The host could not run it, with `reason` |

`removed_by` names who removed a runner's container when the host did, so its exit is never read as the runner's own error. `orphans` lists containers of the runner's name that outlived a failed start, which its deletion removes.

## Runner events: `GET /v1/events`

The answer is `application/x-ndjson`, one JSON object per line of at most 64 KiB. The first line is a heartbeat, and the host writes one every 30 seconds while no runner changes. A client treats a stream silent past three heartbeats as a failed link.

```json
{"type": "heartbeat", "time": "…", "instance_id": "a057c65d57ec99da"}
{"type": "runner", "time": "…", "instance_id": "a057c65d57ec99da", "runner": {"name": "…", "state": "starting", …}}
{"type": "restarting", "time": "…", "instance_id": "a057c65d57ec99da"}
```

A `runner` line is a runner whose state changed, in the list's shape. `restarting` is the stream's last line: the host restarts to apply its section, and its connection ends. A host may close the stream of a reader that falls behind, which then reconnects and lists again.

## Deleting a runner: `DELETE /v1/runners/{name}`

The host cuts any work in flight for the runner, stops its container with a 10-second grace, removes it and any orphan of its name, and drops its record. A runner the host does not hold is no error. The answer is `204 No Content`.

With `?diag=true` the host first copies the agent's diagnostics folder, the one the image's `manade.agent-diagnostics` label names, and answers it as an `application/x-tar` of at most 8 MiB. It answers `204` when there is no folder or the tar passes the limit.

## A runner's log: `GET /v1/runners/{name}/logs?tail=N`

The answer is `text/plain; charset=utf-8`: the runner's last `N` lines, 50 by default, 1 to 1000, each ending in a newline, at most 256 KiB, cut at a line. A `tail` out of bounds is `bad_query`, and a path naming no valid runner name is `invalid_path`. A runner whose container the host does not hold is `unknown_runner`.

## Delivering the section: `PUT /v1/section`

The body is at most 1 MiB:

```json
{"settings": {"hosts": {"lan": {}}, "profiles": {"small": {…}}}, "revision": 7}
```

`settings` is an object in the settings document's vocabulary, holding the host's own part and the profiles it serves, which the host reads with the same parser as the control plane. Anything else is `invalid_body`. The section's hash is the SHA-256 of `settings` in its RFC 8785 canonical form, so neither key order, spacing nor `revision` changes it. A host checks the section against its own environment's ceiling and facts and answers how it applies:

```json
{"hash": "458d…", "applies": "applied"}
```

| `applies` | Meaning |
| --- | --- |
| `applied` | The host runs it. Delivering the section the host runs answers this again. |
| `pending_drain` | It changes the host's `open` or `internet` key, which applies once every runner has ended. `waiting` names them. |
| `pending_restart` | It changes a key only a restart applies. The host restarts once every runner has ended. `waiting` names them. |
| `failed` | It failed to apply. The host runs its old section and retries, and `detail` says why. |

A section the host refuses is `section_refused` and changes nothing.

## Status: `GET /v1/status`

The host's account of itself. A host waiting for its first section answers `version`, `section`, `link` and `ceiling` alone. The control plane gives a host work only while the host runs the section last delivered and its egress proof holds.

| Member | What it holds |
| --- | --- |
| `instance_id`, `version` | This run of the host and its build |
| `section` | `state` (`waiting_for_section`, `applied`, `section_refused`, `egress_change_pending`, `restart_pending`, `egress_change_failed`), the `hash` and `revision` it runs, any pending one, the refusal of the last section delivered, and `save_failures` |
| `ceiling` | What the host's environment lets a section set: `allow_open`, `allow_internet`, `allow_ipv6`, `allow_private` and `block6` |
| `profiles` | Each profile's readiness and image in service (below) |
| `policy_hash`, `policy_narrowed_from` | The egress policy the host runs, and the one before a change that only removed targets |
| `probe_deadline_ms`, `probe_running_until` | The probe request's bound, and the deadline of a run in flight |
| `link` | The channel as the host sees it: the address it is connected over, its dial addresses, its certificate's expiry and its last failures |
| `daemon`, `rules`, `dns`, `outward`, `ipv6` | The host's own Docker daemon, egress rules, resolvers and network |
| `limits`, `memory`, `oom`, `data` | What the host's cgroup and data volume allow its jobs |
| `start_latency` | One histogram per daemon call a start makes, `create` and `start` |

### Image pulls and profile readiness

Each `profiles` entry names the profile's `image` reference and, once an image is in service, its `digest` and `image_id`. `ready` holds while a start may run on it. Otherwise `reason` says why, and `detail` says what that means now:

| Reason | Meaning |
| --- | --- |
| `pulling` | The image has not come into service |
| `image_missing` | The daemon no longer held the image at a create, so the host pulls it again |
| `refused` | The registry resolved outside an `internet: false` host's allowed addresses |
| `data_full` | Every profile, while a start the daemon refused for want of space holds the host's starts |
| `egress_change_pending` | Every profile, while the host applies a change of its `open` or `internet` key |
| `egress_change_failed` | Every profile, after a section's rules failed to apply |
| `restart_pending` | Every profile, while the host waits for its runners to end before it restarts |

`failure` and `failed_at` are the last failed pull or check, and `failures` counts them since the host started. A start on a profile that is not ready is `not_ready` with its `reason`.

## The egress probe: `POST /v1/probe`

The host runs its egress probe after any run in progress ends and answers its report, with no body in the request:

```json
{"instance_id": "…", "started_at": "…", "ended_at": "…", "proven": true, "checks": [{"name": "…", "leg": "job", "target": "…", "outcome": "…", "pass": true, "required": true, "unproven": false, "duration_ms": 12}]}
```

`proven` holds only when the run finished and every required check passed. `unproven` says why a run ended before its checks did. A run past `probe_deadline_ms` is `probe_timeout`, and a run the host cancelled because its policy changed is `probe_cancelled`.
