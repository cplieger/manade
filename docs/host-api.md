# The host API

The host API is how the control plane drives a runner host. Its routes, bodies, answers and error codes are the host table's generated OpenAPI document, `internal/hostapi/openapi.gen.json`, which [the host API reference](../internal/hostapi/api-reference.gen.md) renders, and `internal/hostapi/hostapitest` holds the behaviour cases every host passes. This page holds what the document cannot: the channel the API runs on, its time bounds, the runner image labels and how a section applies.

The API names no forge, no account and no repository. A start carries the runner agent's environment as the control plane built it, and the host sets it as given. A value marked `secret` is never logged, listed, sent in an event, a status or an error, and the host's record of the start never holds it. A repeated start of a runner the host holds answers that runner's record and starts nothing, so the control plane may retry a start whose answer it lost.

## The version and the channel

The API has a version such as 1.0. The first number rises when a host and a control plane of the versions before and after can no longer work together, the second when something is added, and a corrected text raises neither. So hosts and control plane can be updated one after the other, in any order, as long as the first number stays. What a second number added is asked only of a host that has it, and a host refuses a setting it does not know. Two tests compare the document and the keys of a section with those of the current version and say which number to raise. A new protection raises the first number, and so does a stricter check or another default of a setting, although no test sees them.

A host dials the control plane and sends `POST /connect` as an HTTP/1.1 upgrade, with `Connection: Upgrade` and `Upgrade: manade-host/1`, where 1 is the version's first number. It names itself in these headers:

| Header | Value |
| --- | --- |
| `Manade-Host` | The host's name |
| `Manade-Api` | The host's version of this API, such as `1.0` |
| `Manade-Build` | The host's build version |
| `Manade-Instance` | An ID for this run of the host |
| `Manade-Section` | The revision of the section the host last applied, absent before its first |

The control plane answers `101 Switching Protocols` with `Upgrade: manade-host/1`. The connection then carries HTTP/2 with prior knowledge: the host serves the API on it, and the control plane is the client.

A host with another first number gets `426 host_version_mismatch` with `Upgrade: manade-host/1` and `Connection: Upgrade`. Its body keeps a shape any version reads: `code`, `message`, which names the side to update, `remediation`, `want` (what the control plane speaks) and `got` (what the host asked for).

Every other refusal before the upgrade, and every answer of `/enrol` and `/renew` but a certificate, is httpwire's error envelope: `code`, `message`, `remediation` and `request_id`, with `retry_after_ms` and a `Retry-After` header when the host should wait:

| Status | Code | When |
| --- | --- | --- |
| 400 | `bad_request` | A header names no valid host or version, or an enrolment's body is malformed |
| 400 | `request_signature` | An enrolment's certificate request is not signed by the key it names |
| 403 | `name_mismatch` | Over TLS, the upgrade's name differs from the host's certificate, or an enrolment's from its join token |
| 403 | `certificate_required` | Over TLS, the host presented no certificate on a route that needs one |
| 403 | `token_unknown`, `token_expired`, `token_used` | The join token is unknown or cancelled, expired, or already spent |
| 404 | `not_found` | Nothing is served at the path |
| 405 | `method_not_allowed` | The route takes `POST`, named in `Allow` |
| 409 | `host_name_in_use` | Over the socket, the name belongs to an enrolled host or a pending join |
| 429 | `rate_limited` | Ten enrolments from the address were refused within a minute |
| 503 | `unavailable` | The control plane cannot decide now; the host retries |

## Time bounds

The host cuts each request at its bound, and the client waits 15 seconds longer so that the host's own answer arrives.

| Route | Bound |
| --- | --- |
| `GET /status`, `POST /runners/launch` | 30 seconds |
| `GET /runners/all`, `GET /runners/{name}/logs`, `POST /section/deliver` | 3 minutes 30 seconds |
| `DELETE /runners/{name}` | 24 minutes 40 seconds: the 10-second stop grace and eight daemon calls of 3 minutes each, plus 30 seconds |
| `POST /probe/run` | The `probe_deadline_ms` the host's status reports |
| `GET /events` | One hour, then the client reconnects and lists again |

An idle events stream writes a heartbeat every 30 seconds, and a client treats a stream with no event past three heartbeats as a failed link. The stream is a `text/event-stream`: each event is one frame named by its type, with no id and no replay. `restarting` is the stream's last event: the host restarts to apply its section, and its connection ends.

## Runner images

A runner image declares its agent in two labels, and the host checks both when it brings the image into service:

| Label | Value |
| --- | --- |
| `manade.agent-diagnostics` | The absolute, clean path of the folder the agent writes its diagnostics to |
| `manade.agent-job-process` | The name of the process the agent runs only while it runs a job, with no `/` |

An image missing either label, or with a malformed value, stays out of service, and its profile reports the failure naming the label.

The host also reads which version of GitHub's runner the image has, from the file `bin/Runner.Listener.deps.json` beside the folder of the first label, where GitHub's own image has it. GitHub sets a day from which it sends no more jobs to an old version, and manade warns as soon as that day is less than 49 days away. An image without the file works, but nobody is warned.

## How a section applies

A section, delivered with `POST /section/deliver`, holds `settings`: an object holding the host's network, the container of each profile it serves, how often it looks for newer images and the control plane's address. The host judges it by the same rules as the control plane, and by its own start file and folders. A profile that breaks a rule meant for protection is left out, and the host's log names it. A body with no `settings`, with a member the API does not define or with a `settings` that is no object is `invalid_body`. The section's hash is the SHA-256 of `settings` in its RFC 8785 canonical form, so neither key order, spacing nor `revision` changes it. A host checks the section against its own environment's ceiling and facts and answers how it applies:

| `applies` | Meaning |
| --- | --- |
| `applied` | The host runs it. Delivering the section the host runs answers this again. |
| `pending_drain` | It changes the host's `internet` key, or widens what a runner reaches (an `allow` entry added or changed, a `block6` entry removed; reordering entries or their ports widens nothing), which applies once every runner has ended. `waiting` names them. A section that also changes a key only a restart applies is `pending_restart`. |
| `pending_restart` | It changes a key only a restart applies: `dns`, `open`, `ipv6`, the subnet, or, on an enrolled host with no `MANADE_CONTROL_PLANE`, a new `pool.host_address` in an address family the namespace lacks. The host restarts once every runner has ended. `waiting` names them. |
| `failed` | It failed to apply. The host runs its old section and retries, and `detail` names the step that failed, and its cause when there is one, in fixed words. |

A section the host refuses is `section_refused` and changes nothing.
