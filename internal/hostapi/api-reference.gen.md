# manade host API 3

Wire version\: `779b4b4f7e787dd4`

- [Overview](#overview)
- [Shared concepts](#shared-concepts)
  - [The error envelope](#the-error-envelope)
  - [The wire version](#the-wire-version)
  - [Request ids](#request-ids)
  - [Request bodies](#request-bodies)
  - [Streams and the change feed](#streams-and-the-change-feed)
  - [Caching, waits and HTTP versions](#caching-waits-and-http-versions)
  - [How the TypeScript client reads an answer](#how-the-typescript-client-reads-an-answer)
- [Area `events`](#area-events)
  - [`GET /events` events.stream](#get-events-eventsstream)
- [Area `probe`](#area-probe)
  - [`POST /probe/run` probe.run](#post-proberun-proberun)
- [Area `runners`](#area-runners)
  - [`GET /runners/all` runners.all](#get-runnersall-runnersall)
  - [`DELETE /runners/{name}` runners.delete](#delete-runnersname-runnersdelete)
  - [`POST /runners/launch` runners.launch](#post-runnerslaunch-runnerslaunch)
  - [`GET /runners/{name}/logs` runners.logs](#get-runnersnamelogs-runnerslogs)
- [Area `section`](#area-section)
  - [`POST /section/deliver` section.deliver](#post-sectiondeliver-sectiondeliver)
- [Area `status`](#area-status)
  - [`GET /status` status.get](#get-status-statusget)
- [Shapes](#shapes)
  - [Shape `Agent`](#shape-agent)
  - [Shape `CallLatency`](#shape-calllatency)
  - [Shape `Ceiling`](#shape-ceiling)
  - [Shape `DNSStatus`](#shape-dnsstatus)
  - [Shape `DaemonStatus`](#shape-daemonstatus)
  - [Shape `DataStatus`](#shape-datastatus)
  - [Shape `EnvVar`](#shape-envvar)
  - [Shape `EnvelopeField`](#shape-envelopefield)
  - [Shape `EnvelopeRange`](#shape-enveloperange)
  - [Shape `Event`](#shape-event)
  - [Shape `GitHubStatus`](#shape-githubstatus)
  - [Shape `HostLimits`](#shape-hostlimits)
  - [Shape `IPv6Status`](#shape-ipv6status)
  - [Shape `Limits`](#shape-limits)
  - [Shape `LinkFailure`](#shape-linkfailure)
  - [Shape `LinkStatus`](#shape-linkstatus)
  - [Shape `MemoryStatus`](#shape-memorystatus)
  - [Shape `OOMStatus`](#shape-oomstatus)
  - [Shape `Outward`](#shape-outward)
  - [Shape `OwnAddressStatus`](#shape-ownaddressstatus)
  - [Shape `ProbeCheck`](#shape-probecheck)
  - [Shape `ProbeReport`](#shape-probereport)
  - [Shape `ProfileStatus`](#shape-profilestatus)
  - [Shape `RangeUnit`](#shape-rangeunit)
  - [Shape `RulesStatus`](#shape-rulesstatus)
  - [Shape `Runner`](#shape-runner)
  - [Shape `RunnerAnswer`](#shape-runneranswer)
  - [Shape `RunnerList`](#shape-runnerlist)
  - [Shape `RunnerRequest`](#shape-runnerrequest)
  - [Shape `Section`](#shape-section)
  - [Shape `SectionAnswer`](#shape-sectionanswer)
  - [Shape `SectionProblem`](#shape-sectionproblem)
  - [Shape `SectionRefusal`](#shape-sectionrefusal)
  - [Shape `SectionStatus`](#shape-sectionstatus)
  - [Shape `Status`](#shape-status)
  - [Shape `Upstream`](#shape-upstream)
  - [Shape `Usage`](#shape-usage)

## Overview

The API a runner host serves to the control plane over the link it opened.

## Shared concepts

### The error envelope

Every refusal is one JSON object of at most 65,536 bytes (`MaxEnvelopeBytes` in Go, `MAX_ENVELOPE_BYTES` in TypeScript), decoded from its bytes by the same rules in Go (`DecodeEnvelope`) and TypeScript (`decodeEnvelope`)\: UTF-8 text with no byte order mark, nested at most 10,000 deep, naming no member twice in any object ([RFC 7493](https://www.rfc-editor.org/rfc/rfc7493) section 2.3), and each integer member a number whose exact value is a whole number, so `1.5e3` is 1500 and `1.00000000000000001` is no `retry_after_ms`. A reader reads an error body to that budget at most and treats a longer one as a failed read; the binder cuts a refusal's `fields` to fit it. The budget is apart from any download limit.

Its members are\:

- `code`\: required, one or more lowercase ASCII letters, digits and `_`.
- `message`\: required, at most 4 KiB.
- `remediation`\: required, at most 4 KiB.
- `request_id`\: required, this request's id, except that a replayed answer keeps the first request's.
- `reason`\: optional, the same grammar as `code`, at most 64 bytes.
- `fields`\: optional, at most 100 entries of `path`, `code`, `message` and, only on code `range`, `range`\: `of` (`value`, `characters`, `bytes` or `items`) with optional `min` and `max`, integers within ±(2^53 - 1) and `min` at most `max`. The writer writes a `path` in errcode's grammar (dotted members, each an ASCII letter then letters, digits and `_` in the case the row declares, each with optional `[...]` elements of 1 to 128 bytes), a `code` that is one of errcode's eight field codes or a code of the row's union, and the `message` itself\: one fixed sentence per field code, or the row code's remediation.
- `retry_after_ms`\: optional, an integer from 0 to 2^53 - 1.
- `upstream`\: optional, the other service behind a failure\: `service`, required, in the same grammar, and `status`, optional, from 100 to 599.
- `detail`\: optional, the code's typed detail\: a JSON object with at most 100 members per object and 100 items per array, nested at most 8 deep (the detail itself is 1), at most 4 KiB as RFC 8785 encodes it, and every string, member names included, one line of at most 512 bytes.

A known member present as `null` breaks its rule, and an unknown member is ignored, `null` or not. `internal_error` carries the message `internal error` and no optional member. A fault before a row's handler ran answers `internal_not_run` (500, `no_effect`) where nothing acted, so `internal_error` always means the request may have run. On a `Keyed` row, a panic while the request is read into the row's types is settled with the run, and answers `outcome_unknown` unless settlement finds the run's record ([Idempotency](https://github.com/cplieger/go/blob/dev/httpwire/docs/binder.md#idempotency)). [Answers and errors](https://github.com/cplieger/go/blob/dev/httpwire/docs/binder.md#answers-and-errors), in the server's guide, says when the server answers one code in place of another. No member carries another service's text\: a handler words a reason itself, in `message`, a `reason` or a typed `detail`, from facts it checked.

A refusal sent as written before the binder reads a `Keyed` row's idempotency slot carries `pre_lookup` in the document's `x-error-codes`\: it reports nothing about the key, so a resend under the same key may run. Whether the request had an effect is `no_effect`'s alone, which a `pre_lookup` code may lack, such as a guard's throttle that still counts the request. A `Keyed` row's own code is never `pre_lookup`.

`outcome_unknown` (502) answers a write whose effect is not known\: it may have run, so the person reads its result before sending it again. A row's union holds it exactly when the row can answer it. On a `Keyed` row the binder answers it to a run whose outcome the store does not establish, and a resend under the key replays the record that run committed or runs once more; it is httpwire's own code, never kept from a handler. Whether a `Keyed` client resends under the same `Idempotency-Key` is the client's choice. Any other write answers it through an `Owners` mapping that sends a store's unknown-commit error to it. A row that records an outside write's state answers a success naming that state, never `outcome_unknown`.

`action_unresolved` (409, `no_effect`) is a handler's refusal of a press while an earlier act on the same object has no settled outcome (app API layer guide 4.7); httpwire never answers it on its own. Its detail, `ActionUnresolved` in Go, carries `action_id`, the row that holds that act's state, and `since`, the time of the press it waits on. The code has no fixed delay\: an answer carries `retry_after_ms` and `Retry-After` when the handler sets `Error.RetryAfter` to the time left in the act's bound. An app's catalog set may give it other words but not another detail type. A `Keyed` row's handler that answers it keeps it, so a resend under the key replays it.

### The wire version

Every answer carries `Wire-Version`, whatever a handler set. A write may send it too\: a write that names another one answers `wire_mismatch` (409), and so does a `Keyed` write naming none; any other request naming none passes. The binder answers `wire_mismatch` before any handler, so a client reads it as a refusal with `no_effect` and `pre_lookup` whatever the document says; any other answer to a write under another version is unknown to it.

The wire version is the first 16 lowercase hex characters of the SHA-256 of the committed document's bytes. Any edit to them moves it, a description's or the layout's included, so a release that changes only the document's text has a new wire version too.

### Request ids

`X-Request-Id` goes both ways. An answer's id is the context's id, else a valid inbound one, else a fresh one; a `Keyed` row's request always gets a fresh one, never the inbound one. Every answer carries this request's id, whatever a handler set, and a refusal's `request_id` is the same id, except that a replayed answer keeps the first request's.

### Request bodies

A row takes no request body, a JSON body or a bytes body of the media types its operation's `requestBody` lists. A bytes body is required\: an empty one answers `bad_body` (400) before the handler runs. One sent as another media type, or with two `Content-Type` field lines, answers `unsupported_media_type` (415); one declaring a length over the row's cap answers `body_too_large` (413) before the handler runs, and one that passes the cap while the handler reads it `upload_over_cap` (413, which may have run).

A JSON body is sent with `Content-Type: application/json` (a charset, if given, is `utf-8`); anything else answers `unsupported_media_type` (415). It must be one JSON value of UTF-8 text naming no member twice ([RFC 8259](https://www.rfc-editor.org/rfc/rfc8259) sections 4 and 8\: an unpaired surrogate escape is refused too), else `bad_body`; a Unicode noncharacter, literal or escaped, is admitted as sent. It is then decoded into the row's type, which admits no member the type does not declare, and a refusal there answers `invalid_body` (400). A path value outside its type answers `invalid_path` (404). A query that breaks its row's types answers `bad_query` (400), with `fields` naming each refused parameter whose path the envelope can carry, and a query string that does not parse answers it with no `fields`.

### Streams and the change feed

A `Stream` row answers `text/event-stream`, the [server-sent events](https://html.spec.whatwg.org/multipage/server-sent-events.html) format. Its operation's 200 lists each event it sends under `x-events`, with the event's name and the schema of its `data`, one JSON value. httpwire does not write or check an event\: the server's publisher keeps each event's `data` within its schema's bounds and writes its sets sorted by wire text, repeats dropped.

The change feed is the one stream whose operation carries `x-feed`, naming the version of its frame format; [feedwire](https://github.com/cplieger/go/tree/dev/sse/feedwire) describes its `changed` and `listening` frames. Every 2xx of a row with `Changes` carries `Feed-Position`, the feed's position taken before the read\: an [RFC 9651](https://www.rfc-editor.org/rfc/rfc9651) dictionary with one member per source, such as `store=1234;epoch="9f2c4e1a7b3d5f60819a2b3c4d5e6f70"`.

### Caching, waits and HTTP versions

Every answer carries `Cache-Control: no-store`, refusals, replays and bodiless answers included, whatever a handler set; a stream its producer writes carries `Cache-Control: no-store, no-transform`, so no compliant proxy transforms its events; one may still buffer them.

A refusal that carries a wait carries `Retry-After` in whole seconds, rounded up; the envelope's `retry_after_ms` gives the wait in milliseconds, rounded up. Every 429 has one. A `Retry-After` set in front of the server's writer, such as by a listener-wide rate limiter, can come with no `retry_after_ms`. The server's guide, [Answers and errors](https://github.com/cplieger/go/blob/dev/httpwire/docs/binder.md#answers-and-errors), says when a refusal carries a wait.

A row may also take request headers of its own, each an `in: header` parameter of its operation. A header name matches in any case. Each takes one value, and a required one missing, one sent twice, or a value outside its schema answers `bad_header` (400) with no `fields`, since a header name is never a field path. No row takes `Wire-Version`, `Wire-Passive`, `Account-Expect`, `X-Request-Id`, `Idempotency-Key`, `If-Match`, `If-None-Match`, a credential, body framing or connection header, or `Client-Version` as its own.

A client sends `Wire-Passive: ?1` on a read it starts on its own, such as the change feed's re-read after a `changed` frame or its catch-up, so the server counts the read as a poll, not as the person's activity. The first read when a view opens and a read the person asks for carry none. Only `?1` marks a read passive; the app's guard decides what counts as activity. Every row accepts it, and it changes nothing in the answer.

A `Raw` row answers over HTTP/1.1 or HTTP/2 only\: an HTTP/1.0 request to one answers `http11_required` (426, `no_effect` and `pre_lookup`) with `Upgrade: HTTP/1.1` and `Connection: Upgrade, close`, since HTTP/1.0 reads a closed connection as the answer's end and a cut download would read as whole. Every other row serves HTTP/1.0.

### How the TypeScript client reads an answer

`clientRequest` answers by the first of these rules that applies, and a failure is returned, never thrown.

#### Rule 1

`invalid`, with nothing sent\: an `undefined` spec; a spec whose method and path, as URL parsing resolves it with its dot segments, do not match its `route` (a HEAD matches its GET row's route, each `{name}` one non-empty segment, the path on the page's origin without userinfo); an `answers` status outside 2xx, `ifNoneMatch` on a method other than GET, a header `Headers` refuses, one named twice in any case, or one the transport sets; `replay` on a GET or HEAD, beside `setsAccount` or `ifNoneMatch`, or with a bytes body or answer; a spec with `replay` and no `opts.key` or one that is not 22 to 255 base64url characters, or without `replay` and with an `opts.key`; a `wire` that is not 16 lowercase hex digits; and an `opts.expect` that is no sf-string.

#### Rule 2

`network`, `timeout`, `cancelled`\: `network` and `timeout` mean no answer arrived; `cancelled` is the caller's signal firing, or an answer discarded because the signed-in account changed during the call (any answer to a read, or a write's 2xx or 3xx). `sent` is false only when the signal or the timeout had already fired before `fetch` was called; on a write, `sent: true` leaves the outcome unknown.

#### Rule 3

A redirect, either the browser's opaque one (the status-0 answer with no headers that is all `redirect: "manual"` lets a script see) or the 301, 302, 303, 307 or 308 itself in a runtime that does not filter it, such as Node\: `unexpected`, status 0.

#### Rule 4

Authority, before any success, 304 or envelope. Rules 5 to 7 read only an answer carrying a well-formed `Wire-Version`, which on a write must equal the spec's `wire` it sent. An answer with none, a malformed one, two combined (`a, b`), or on a write one other than the spec's `wire`, is `unexpected` with its status, a 304 or an envelope included. The one exception is a write's JSON 409 under another well-formed version whose envelope's code is `wire_mismatch`\: the binder answers it before any handler under every version, so it is `http` and the write ran nothing. A well-formed other version on a GET or HEAD is accepted and tells the page a new API version is out. The listener's own refusals in front of the API, such as `non_canonical_path` or `host_not_allowed`, carry the API's version when the app builds its writers with httpwire's `api.Responder()`, so they read as `http` like a row's own.

#### Rule 5

304 to a spec carrying `ifNoneMatch` (sent as `If-None-Match`)\: `{ok: true, status: 304, notModified: true, headers}`, before any success check or body read. A 304 to any other spec is `decode`.

#### Rule 6

A 2xx in `spec.answers`\: its body is decoded with `decode(body, response.status)`, read as `answers` declares for that status\: a `Blob` for `bytes`, the parsed JSON for `json`, `undefined` for `none`, which must be empty. A `types` entry carries no parameters, and the transport compares a media type by type and subtype alone. JSON is read as UTF-8 with a fatal decoder and refused when it names a member twice or holds a number token that rounds onto an integer it does not spell (`9007199254740993`). A wrong media type or a `decode` that throws is `decode`.

#### Rule 7

A 4xx or 5xx envelope\: `http` when `spec.codes` lists its code and `refused` otherwise, keeping its status, code and envelope. An `http` result also carries the envelope's `upstream` and `detail` when the envelope has them, and never invents one it lacks.

#### Rule 8

Any other 4xx or 5xx\: `unexpected`, with its status.

#### Rule 9

Anything else, such as an undeclared 2xx or a 300\: `decode`.

#### Body reads that fail

A body read that fails after the headers, under rule 6 or 7, is `truncated`, or `cancelled` or `timeout` when the caller's signal or the timeout aborted it.

## Area `events`

The stream of runner changes the host sends while its link is open.

### `GET /events` events.stream

Stream runner changes

Streams each runner change and a heartbeat while none changes; restarting is the last event before the host restarts. The request is authenticated by the listener that admitted the host's link.

Access\: public\: no credential

Answers of events.stream

| Status | Answer |
| --- | --- |
| 200 OK | an event stream (`text/event-stream`) of the events below |

Events of events.stream

| Event | Data |
| --- | --- |
| `heartbeat` | [`Event`](#shape-event) |
| `restarting` | [`Event`](#shape-event) |
| `runner` | [`Event`](#shape-event) |

Errors of events.stream

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `forwarded_proto_required` | yes | yes | | [the error envelope](#the-error-envelope) | Set the proxy to replace X-Forwarded-Proto with the scheme its client used, as exactly one field, and to take credentials only over its client's HTTPS. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `non_canonical_path` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the path exactly as the API documents it, with no empty, "." or ".." segment, written or percent-encoded, no percent-encoded "/" or "\\" inside a segment, and every byte but a letter, a digit and -.\_\~\!\$\&'()\*+,;=\:\@ percent-encoded. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the request over HTTPS. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | yes | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 403 | `loopback_only` | yes | yes | | [the error envelope](#the-error-envelope) | Call this endpoint from the server's own host. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 500 | `streaming_unsupported` | no | no | | [the error envelope](#the-error-envelope) | Report the request id to the server's operator; the server cannot stream events through its response writer. |
| 503 | `starting` | yes | no | | [the error envelope](#the-error-envelope) | Retry once the host has brought its section up. |
| 503 | `waiting_for_section` | yes | no | | [the error envelope](#the-error-envelope) | Deliver the host its section first. |

## Area `probe`

The egress probe, which checks what the host's jobs can reach.

### `POST /probe/run` probe.run

Run the egress probe

Runs the egress probe after any run in progress ends. The request is authenticated by the listener that admitted the host's link.

Access\: public\: no credential

Parameters of probe.run

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of probe.run

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`ProbeReport`](#shape-probereport) |

Errors of probe.run

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `forwarded_proto_required` | yes | yes | | [the error envelope](#the-error-envelope) | Set the proxy to replace X-Forwarded-Proto with the scheme its client used, as exactly one field, and to take credentials only over its client's HTTPS. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `non_canonical_path` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the path exactly as the API documents it, with no empty, "." or ".." segment, written or percent-encoded, no percent-encoded "/" or "\\" inside a segment, and every byte but a letter, a digit and -.\_\~\!\$\&'()\*+,;=\:\@ percent-encoded. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the request over HTTPS. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | yes | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 403 | `loopback_only` | yes | yes | | [the error envelope](#the-error-envelope) | Call this endpoint from the server's own host. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `probe_cancelled` | yes | no | | [the error envelope](#the-error-envelope) | Run the probe again under the host's current policy. |
| 409 | `wire_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Reload the client\: the server's API changed since it loaded. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `starting` | yes | no | | [the error envelope](#the-error-envelope) | Retry once the host has brought its section up. |
| 503 | `waiting_for_section` | yes | no | | [the error envelope](#the-error-envelope) | Deliver the host its section first. |
| 504 | `probe_timeout` | yes | no | | [the error envelope](#the-error-envelope) | Run the probe again. |

## Area `runners`

The runners the host holds\: their containers, records, logs and diagnostics.

### `GET /runners/all` runners.all

List the runners

Answers every runner the host holds. The request is authenticated by the listener that admitted the host's link.

Access\: public\: no credential

Answers of runners.all

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`RunnerList`](#shape-runnerlist) |

Errors of runners.all

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `forwarded_proto_required` | yes | yes | | [the error envelope](#the-error-envelope) | Set the proxy to replace X-Forwarded-Proto with the scheme its client used, as exactly one field, and to take credentials only over its client's HTTPS. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `non_canonical_path` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the path exactly as the API documents it, with no empty, "." or ".." segment, written or percent-encoded, no percent-encoded "/" or "\\" inside a segment, and every byte but a letter, a digit and -.\_\~\!\$\&'()\*+,;=\:\@ percent-encoded. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the request over HTTPS. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | yes | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 403 | `loopback_only` | yes | yes | | [the error envelope](#the-error-envelope) | Call this endpoint from the server's own host. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `starting` | yes | no | | [the error envelope](#the-error-envelope) | Retry once the host has brought its section up. |
| 503 | `waiting_for_section` | yes | no | | [the error envelope](#the-error-envelope) | Deliver the host its section first. |

### `DELETE /runners/{name}` runners.delete

Remove a runner

Stops and removes the runner's container and its record; with `diag`, answers its `_diag` tar first, or 204 when it has none. The request is authenticated by the listener that admitted the host's link.

Access\: public\: no credential

Parameters of runners.delete

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `64` bytes | |
| `diag` | query | no | boolean | | |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of runners.delete

| Status | Answer |
| --- | --- |
| 200 OK | bytes of `application/x-tar` |
| 204 No Content | no body |

Errors of runners.delete

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `forwarded_proto_required` | yes | yes | | [the error envelope](#the-error-envelope) | Set the proxy to replace X-Forwarded-Proto with the scheme its client used, as exactly one field, and to take credentials only over its client's HTTPS. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `non_canonical_path` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the path exactly as the API documents it, with no empty, "." or ".." segment, written or percent-encoded, no percent-encoded "/" or "\\" inside a segment, and every byte but a letter, a digit and -.\_\~\!\$\&'()\*+,;=\:\@ percent-encoded. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the request over HTTPS. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | yes | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 403 | `loopback_only` | yes | yes | | [the error envelope](#the-error-envelope) | Call this endpoint from the server's own host. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `wire_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Reload the client\: the server's API changed since it loaded. |
| 426 | `http11_required` | yes | yes | | [the error envelope](#the-error-envelope) | Retry over HTTP/1.1 or HTTP/2. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `starting` | yes | no | | [the error envelope](#the-error-envelope) | Retry once the host has brought its section up. |
| 503 | `waiting_for_section` | yes | no | | [the error envelope](#the-error-envelope) | Deliver the host its section first. |

### `POST /runners/launch` runners.launch

Launch a runner

Records the runner and answers at once; a runner the host already holds answers its record. The request is authenticated by the listener that admitted the host's link.

Access\: public\: no credential

Request body\: JSON [`RunnerRequest`](#shape-runnerrequest)

Parameters of runners.launch

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of runners.launch

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`RunnerAnswer`](#shape-runneranswer) |

Reasons of runners.launch

| Code | Reasons |
| --- | --- |
| `not_ready` | `pulling`, `image_missing`, `refused`, `data_full`, `egress_change_pending`, `egress_change_failed`, `restart_pending`, `own_address_unknown`, `stopping` |

Errors of runners.launch

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `bad_body` | yes | yes | | [the error envelope](#the-error-envelope) | Fix the request body as the fields describe, then resend it. |
| 400 | `forwarded_proto_required` | yes | yes | | [the error envelope](#the-error-envelope) | Set the proxy to replace X-Forwarded-Proto with the scheme its client used, as exactly one field, and to take credentials only over its client's HTTPS. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `invalid_body` | yes | no | | [the error envelope](#the-error-envelope) | Fix the fields the error names, then send the request again. |
| 400 | `non_canonical_path` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the path exactly as the API documents it, with no empty, "." or ".." segment, written or percent-encoded, no percent-encoded "/" or "\\" inside a segment, and every byte but a letter, a digit and -.\_\~\!\$\&'()\*+,;=\:\@ percent-encoded. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the request over HTTPS. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | yes | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 403 | `loopback_only` | yes | yes | | [the error envelope](#the-error-envelope) | Call this endpoint from the server's own host. |
| 403 | `profile_refused` | yes | no | | [the error envelope](#the-error-envelope) | List this host in the profile, or start the runner on a host the profile lists. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 404 | `unknown_profile` | yes | no | | [the error envelope](#the-error-envelope) | Deliver a section that defines the profile before starting a runner of it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `not_ready` | yes | no | | [the error envelope](#the-error-envelope) | Retry once the host reports the profile ready; the reason says what it waits for. |
| 409 | `wire_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Reload the client\: the server's API changed since it loaded. |
| 413 | `body_too_large` | yes | yes | | [the error envelope](#the-error-envelope) | Send a smaller request body. |
| 415 | `unsupported_media_type` | yes | yes | | [the error envelope](#the-error-envelope) | Send the body as JSON, with Content-Type\: application/json. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `starting` | yes | no | | [the error envelope](#the-error-envelope) | Retry once the host has brought its section up. |
| 503 | `waiting_for_section` | yes | no | | [the error envelope](#the-error-envelope) | Deliver the host its section first. |

### `GET /runners/{name}/logs` runners.logs

Read a runner's log

Answers the runner's last tail lines. The request is authenticated by the listener that admitted the host's link.

Access\: public\: no credential

Parameters of runners.logs

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `64` bytes | |
| `tail` | query | no | integer | `1` to `1000` | |

Answers of runners.logs

| Status | Answer |
| --- | --- |
| 200 OK | bytes of `text/plain` |

Errors of runners.logs

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `bad_query` | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| 400 | `forwarded_proto_required` | yes | yes | | [the error envelope](#the-error-envelope) | Set the proxy to replace X-Forwarded-Proto with the scheme its client used, as exactly one field, and to take credentials only over its client's HTTPS. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `non_canonical_path` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the path exactly as the API documents it, with no empty, "." or ".." segment, written or percent-encoded, no percent-encoded "/" or "\\" inside a segment, and every byte but a letter, a digit and -.\_\~\!\$\&'()\*+,;=\:\@ percent-encoded. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the request over HTTPS. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | yes | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 403 | `loopback_only` | yes | yes | | [the error envelope](#the-error-envelope) | Call this endpoint from the server's own host. |
| 404 | `invalid_path` | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 404 | `unknown_runner` | yes | no | | [the error envelope](#the-error-envelope) | List the host's runners and name one it holds. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 426 | `http11_required` | yes | yes | | [the error envelope](#the-error-envelope) | Retry over HTTP/1.1 or HTTP/2. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `starting` | yes | no | | [the error envelope](#the-error-envelope) | Retry once the host has brought its section up. |
| 503 | `waiting_for_section` | yes | no | | [the error envelope](#the-error-envelope) | Deliver the host its section first. |

## Area `section`

The host's section of the control plane's settings, which the host checks, writes and applies.

### `POST /section/deliver` section.deliver

Deliver the host's section

Checks the section, writes it and applies it, answering how. The request is authenticated by the listener that admitted the host's link.

Access\: public\: no credential

Request body\: JSON [`Section`](#shape-section)

Parameters of section.deliver

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | exactly `16` characters; pattern `"^[\\x20-\\x7E]*$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of section.deliver

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`SectionAnswer`](#shape-sectionanswer) |

Errors of section.deliver

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `bad_body` | yes | yes | | [the error envelope](#the-error-envelope) | Fix the request body as the fields describe, then resend it. |
| 400 | `forwarded_proto_required` | yes | yes | | [the error envelope](#the-error-envelope) | Set the proxy to replace X-Forwarded-Proto with the scheme its client used, as exactly one field, and to take credentials only over its client's HTTPS. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `invalid_body` | yes | no | | [the error envelope](#the-error-envelope) | Fix the fields the error names, then send the request again. |
| 400 | `non_canonical_path` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the path exactly as the API documents it, with no empty, "." or ".." segment, written or percent-encoded, no percent-encoded "/" or "\\" inside a segment, and every byte but a letter, a digit and -.\_\~\!\$\&'()\*+,;=\:\@ percent-encoded. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the request over HTTPS. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | yes | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 403 | `loopback_only` | yes | yes | | [the error envelope](#the-error-envelope) | Call this endpoint from the server's own host. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 409 | `wire_mismatch` | yes | yes | | [the error envelope](#the-error-envelope) | Reload the client\: the server's API changed since it loaded. |
| 413 | `body_too_large` | yes | yes | | [the error envelope](#the-error-envelope) | Send a smaller request body. |
| 415 | `unsupported_media_type` | yes | yes | | [the error envelope](#the-error-envelope) | Send the body as JSON, with Content-Type\: application/json. |
| 422 | `section_refused` | yes | no | | [the error envelope](#the-error-envelope) | Fix each field the refusal names, then deliver the section again. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| 503 | `applying` | yes | no | | [the error envelope](#the-error-envelope) | Deliver the section again once the host has applied the one before. |
| 503 | `starting` | yes | no | | [the error envelope](#the-error-envelope) | Retry once the host has brought its section up. |
| 503 | `waiting_for_section` | yes | no | | [the error envelope](#the-error-envelope) | Deliver the host its section first. |

## Area `status`

The host's link, section, limits, profiles and checks.

### `GET /status` status.get

Read the host's status

Answers the host's link, section, limits, profiles and checks. The request is authenticated by the listener that admitted the host's link.

Access\: public\: no credential

Answers of status.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Status`](#shape-status) |

Errors of status.get

| Status | Code | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| 400 | `forwarded_proto_required` | yes | yes | | [the error envelope](#the-error-envelope) | Set the proxy to replace X-Forwarded-Proto with the scheme its client used, as exactly one field, and to take credentials only over its client's HTTPS. |
| 400 | `idempotency_key_unsupported` | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| 400 | `non_canonical_path` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the path exactly as the API documents it, with no empty, "." or ".." segment, written or percent-encoded, no percent-encoded "/" or "\\" inside a segment, and every byte but a letter, a digit and -.\_\~\!\$\&'()\*+,;=\:\@ percent-encoded. |
| 403 | `auth_https_required` | yes | yes | | [the error envelope](#the-error-envelope) | Resend the request over HTTPS. |
| 403 | `cross_origin_refused` | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| 403 | `host_not_allowed` | yes | yes | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| 403 | `loopback_only` | yes | yes | | [the error envelope](#the-error-envelope) | Call this endpoint from the server's own host. |
| 404 | `not_found` | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| 405 | `method_not_allowed` | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| 500 | `internal_error` | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| 500 | `internal_not_run` | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |

## Shapes

### Shape `Agent`

A member not listed here is refused.

Members of Agent

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `env` | array of [`EnvVar`](#shape-envvar) or null | yes | |

### Shape `CallLatency`

An answer may carry members not listed here; a client ignores them.

Members of CallLatency

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `buckets` | array of integer or null | yes | |
| `call` | string | yes | |
| `count` | integer | yes | `0` to `9007199254740991` |
| `sum` | number | yes | |

### Shape `Ceiling`

An answer may carry members not listed here; a client ignores them.

Members of Ceiling

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `allow_internet` | boolean | yes | |
| `allow_ipv6` | boolean | yes | |
| `allow_open` | boolean | yes | |
| `allow_private` | array of string or null | yes | |
| `block` | array of string or null | yes | |
| `warnings` | array of string | no | |

### Shape `DNSStatus`

An answer may carry members not listed here; a client ignores them.

Members of DNSStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `configured` | array of string or null | yes | |
| `original` | array of string or null | yes | |
| `original_unknown` | boolean | yes | |

### Shape `DaemonStatus`

An answer may carry members not listed here; a client ignores them.

Members of DaemonStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `storage_driver` | string | yes | |
| `version` | string | yes | |

### Shape `DataStatus`

An answer may carry members not listed here; a client ignores them.

Members of DataStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `free` | integer | yes | `0` to `9007199254740991` |
| `size` | integer | yes | `0` to `9007199254740991` |

### Shape `EnvVar`

A member not listed here is refused.

Members of EnvVar

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `name` | string | yes | |
| `secret` | boolean | yes | |
| `value` | string | yes | |

### Shape `EnvelopeField`

An answer may carry members not listed here; a client ignores them.

Members of EnvelopeField

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | yes | |
| `message` | string | yes | |
| `path` | string | yes | |
| `range` | [`EnvelopeRange`](#shape-enveloperange) | no | |

### Shape `EnvelopeRange`

An answer may carry members not listed here; a client ignores them.

Members of EnvelopeRange

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `max` | integer | no | `-9007199254740991` to `9007199254740991` |
| `min` | integer | no | `-9007199254740991` to `9007199254740991` |
| `of` | [`RangeUnit`](#shape-rangeunit) | yes | |

### Shape `Event`

An answer may carry members not listed here; a client ignores them.

Members of Event

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `instance_id` | string | yes | |
| `runner` | [`Runner`](#shape-runner) | no | |
| `time` | string | yes | format `"date-time"` |
| `type` | string | yes | |

### Shape `GitHubStatus`

An answer may carry members not listed here; a client ignores them.

Members of GitHubStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `addresses` | integer | yes | `0` to `9007199254740991` |
| `domains_at` | string | yes | format `"date-time"` |
| `refused` | integer | yes | `0` to `9007199254740991` |
| `source` | string | yes | |

### Shape `HostLimits`

An answer may carry members not listed here; a client ignores them.

Members of HostLimits

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `cpuset` | string | yes | |
| `disk` | boolean | yes | |
| `memory` | integer | yes | `0` to `9007199254740991` |
| `milli_cpus` | integer | yes | `0` to `9007199254740991` |
| `pids` | integer | yes | `0` to `9007199254740991` |

### Shape `IPv6Status`

An answer may carry members not listed here; a client ignores them.

Members of IPv6Status

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `prefix` | string | no | |
| `reason` | string | no | |

### Shape `Limits`

An answer may carry members not listed here; a client ignores them.

Members of Limits

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `disk` | integer | no | `0` to `9007199254740991` |
| `memory` | integer | yes | `0` to `9007199254740991` |
| `milli_cpus` | integer | no | `0` to `9007199254740991` |

### Shape `LinkFailure`

An answer may carry members not listed here; a client ignores them.

Members of LinkFailure

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `at` | string | yes | format `"date-time"` |
| `error` | string | yes | |

### Shape `LinkStatus`

An answer may carry members not listed here; a client ignores them.

Members of LinkStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `certificate_not_after` | string | no | format `"date-time"` |
| `error` | string | no | |
| `last_good` | string | no | |
| `newest` | string | no | |
| `newest_failure` | [`LinkFailure`](#shape-linkfailure) | no | |
| `over` | string | no | |
| `problem` | string | no | |
| `renewal_failure` | [`LinkFailure`](#shape-linkfailure) | no | |

### Shape `MemoryStatus`

An answer may carry members not listed here; a client ignores them.

Members of MemoryStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `admissible` | integer | yes | `0` to `9007199254740991` |
| `limit` | integer | yes | `0` to `9007199254740991` |
| `own` | integer | yes | `0` to `9007199254740991` |
| `reserve` | integer | yes | `0` to `9007199254740991` |
| `reserve_runners` | integer | yes | `0` to `9007199254740991` |

### Shape `OOMStatus`

An answer may carry members not listed here; a client ignores them.

Members of OOMStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `absent` | string | no | |
| `kills` | integer | no | `0` to `9007199254740991` |
| `subtree_wide` | boolean | yes | |

### Shape `Outward`

An answer may carry members not listed here; a client ignores them.

Members of Outward

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `address` | string | yes | |
| `address6` | string | no | |
| `gateway` | string | yes | |
| `gateway6` | string | no | |

### Shape `OwnAddressStatus`

An answer may carry members not listed here; a client ignores them.

Members of OwnAddressStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `blocked` | array of string or null | yes | |
| `reason` | string | no | |

### Shape `ProbeCheck`

An answer may carry members not listed here; a client ignores them.

Members of ProbeCheck

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `duration_ms` | integer | yes | `0` to `9007199254740991` |
| `leg` | string | yes | |
| `name` | string | yes | |
| `outcome` | string | yes | |
| `pass` | boolean | yes | |
| `reason` | string | no | |
| `required` | boolean | yes | |
| `target` | string | yes | |
| `unproven` | boolean | yes | |

### Shape `ProbeReport`

An answer may carry members not listed here; a client ignores them.

Members of ProbeReport

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `checks` | array of [`ProbeCheck`](#shape-probecheck) or null | yes | |
| `ended_at` | string | yes | format `"date-time"` |
| `instance_id` | string | yes | |
| `proven` | boolean | yes | |
| `started_at` | string | yes | format `"date-time"` |
| `unproven` | string | no | |

### Shape `ProfileStatus`

An answer may carry members not listed here; a client ignores them.

Members of ProfileStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `checked_at` | string | no | format `"date-time"` |
| `detail` | string | no | |
| `digest` | string | no | |
| `failed_at` | string | no | format `"date-time"` |
| `failure` | string | no | |
| `failures` | integer | yes | `0` to `9007199254740991` |
| `image` | string | yes | |
| `image_id` | string | no | |
| `name` | string | yes | |
| `ready` | boolean | yes | |
| `reason` | string | no | |

### Shape `RangeUnit`

Type\: one of `"value"`, `"characters"`, `"bytes"`, `"items"`

### Shape `RulesStatus`

An answer may carry members not listed here; a client ignores them.

Members of RulesStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `raw_off` | boolean | yes | |
| `restored` | integer | yes | `0` to `9007199254740991` |

### Shape `Runner`

An answer may carry members not listed here; a client ignores them.

Members of Runner

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `blocked_names` | array of string | no | |
| `exit_code` | integer | no | `-2147483648` to `2147483647` |
| `exited_at` | string | no | format `"date-time"` |
| `limits` | [`Limits`](#shape-limits) | yes | |
| `name` | string | yes | |
| `oom_killed` | boolean | yes | |
| `orphans` | array of string | no | |
| `profile` | string | yes | |
| `reason` | string | no | |
| `removed_by` | string | no | |
| `runner_id` | integer | yes | `0` to `9007199254740991` |
| `scope` | string | yes | |
| `started_at` | string | no | format `"date-time"` |
| `state` | string | yes | |
| `usage` | [`Usage`](#shape-usage) | no | |

### Shape `RunnerAnswer`

An answer may carry members not listed here; a client ignores them.

Members of RunnerAnswer

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `instance_id` | string | yes | |
| `runner` | [`Runner`](#shape-runner) | yes | |

### Shape `RunnerList`

An answer may carry members not listed here; a client ignores them.

Members of RunnerList

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `instance_id` | string | yes | |
| `runners` | array of [`Runner`](#shape-runner) or null | yes | |

### Shape `RunnerRequest`

A member not listed here is refused.

Members of RunnerRequest

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `agent` | [`Agent`](#shape-agent) | yes | |
| `profile` | string | yes | |
| `runner_id` | integer | yes | `0` to `9007199254740991` |
| `runner_name` | string | yes | |
| `scope` | string | yes | |

### Shape `Section`

A member not listed here is refused.

Members of Section

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `revision` | integer | yes | `0` to `9007199254740991` |
| `settings` | any JSON value | yes | |

### Shape `SectionAnswer`

An answer may carry members not listed here; a client ignores them.

Members of SectionAnswer

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `applies` | string | yes | |
| `detail` | string | no | |
| `hash` | string | yes | |
| `waiting` | array of string | no | |

### Shape `SectionProblem`

An answer may carry members not listed here; a client ignores them.

Members of SectionProblem

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `message` | string | yes | |
| `path` | string | yes | |

### Shape `SectionRefusal`

An answer may carry members not listed here; a client ignores them.

Members of SectionRefusal

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `at` | string | yes | format `"date-time"` |
| `errors` | array of [`SectionProblem`](#shape-sectionproblem) or null | yes | |
| `hash` | string | yes | |

### Shape `SectionStatus`

An answer may carry members not listed here; a client ignores them.

Members of SectionStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `failed_at` | string | no | format `"date-time"` |
| `failure` | string | no | |
| `hash` | string | no | |
| `pending_hash` | string | no | |
| `pending_revision` | integer | no | `0` to `9007199254740991` |
| `refused` | [`SectionRefusal`](#shape-sectionrefusal) | no | |
| `retry_at` | string | no | format `"date-time"` |
| `revision` | integer | no | `0` to `9007199254740991` |
| `save_failures` | integer | no | `0` to `9007199254740991` |
| `state` | string | yes | |
| `waiting` | array of string | no | |

### Shape `Status`

An answer may carry members not listed here; a client ignores them.

Members of Status

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `ceiling` | [`Ceiling`](#shape-ceiling) | yes | |
| `daemon` | [`DaemonStatus`](#shape-daemonstatus) | yes | |
| `data` | [`DataStatus`](#shape-datastatus) | yes | |
| `dns` | [`DNSStatus`](#shape-dnsstatus) | yes | |
| `github` | [`GitHubStatus`](#shape-githubstatus) | no | |
| `instance_id` | string | yes | |
| `ipv6` | [`IPv6Status`](#shape-ipv6status) | no | |
| `limits` | [`HostLimits`](#shape-hostlimits) | yes | |
| `link` | [`LinkStatus`](#shape-linkstatus) | yes | |
| `memory` | [`MemoryStatus`](#shape-memorystatus) | yes | |
| `oom` | [`OOMStatus`](#shape-oomstatus) | yes | |
| `outward` | [`Outward`](#shape-outward) | yes | |
| `own_address` | [`OwnAddressStatus`](#shape-ownaddressstatus) | no | |
| `policy_hash` | string | no | |
| `policy_narrowed_from` | string | no | |
| `probe_deadline_ms` | integer | yes | `0` to `9007199254740991` |
| `probe_running_until` | string | no | format `"date-time"` |
| `profiles` | array of [`ProfileStatus`](#shape-profilestatus) or null | yes | |
| `rules` | [`RulesStatus`](#shape-rulesstatus) | yes | |
| `section` | [`SectionStatus`](#shape-sectionstatus) | yes | |
| `start_latency` | array of [`CallLatency`](#shape-calllatency) or null | yes | |
| `version` | string | yes | |

### Shape `Upstream`

An answer may carry members not listed here; a client ignores them.

Members of Upstream

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `service` | string | yes | |
| `status` | integer | no | `100` to `599` |

### Shape `Usage`

An answer may carry members not listed here; a client ignores them.

Members of Usage

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `cpu_ms` | integer | yes | `0` to `9007199254740991` |
| `peak_memory` | integer | no | `0` to `9007199254740991` |
| `ran_ms` | integer | yes | `0` to `9007199254740991` |

Generated by wiregen from the OpenAPI document; wire version `779b4b4f7e787dd4`.
