# manade host API 2.0

Version\: `2.0`

- [Overview](#overview)
- [Shared concepts](#shared-concepts)
  - [The error envelope](#the-error-envelope)
  - [The wire version](#the-wire-version)
  - [Request ids](#request-ids)
  - [Request bodies](#request-bodies)
  - [Sending a write again](#sending-a-write-again)
  - [Streams and live lists](#streams-and-live-lists)
  - [Caching, waits and HTTP versions](#caching-waits-and-http-versions)
  - [How the TypeScript client reads an answer](#how-the-typescript-client-reads-an-answer)
- [Area `events`](#area-events)
  - [`GET /events` events.stream](#get-events-eventsstream) - Stream runner changes
- [Area `images`](#area-images)
  - [`POST /images/pull` images.pull](#post-imagespull-imagespull) - Look for a newer image
- [Area `probe`](#area-probe)
  - [`POST /probe/run` probe.run](#post-proberun-proberun) - Run the egress probe
- [Area `runners`](#area-runners)
  - [`GET /runners/all` runners.all](#get-runnersall-runnersall) - List the runners
  - [`DELETE /runners/{name}` runners.delete](#delete-runnersname-runnersdelete) - Remove a runner
  - [`POST /runners/launch` runners.launch](#post-runnerslaunch-runnerslaunch) - Launch a runner
  - [`GET /runners/{name}/logs` runners.logs](#get-runnersnamelogs-runnerslogs) - Read a runner's log
- [Area `section`](#area-section)
  - [`POST /section/deliver` section.deliver](#post-sectiondeliver-sectiondeliver) - Deliver the host's section
- [Area `state`](#area-state)
  - [`GET /state` state.get](#get-state-stateget) - Read the host's status
- [Errors](#errors)
- [Shapes](#shapes)
  - [Shape `Agent`](#shape-agent)
  - [Shape `CallErrors`](#shape-callerrors)
  - [Shape `CallLatency`](#shape-calllatency)
  - [Shape `Ceiling`](#shape-ceiling)
  - [Shape `DNSStatus`](#shape-dnsstatus)
  - [Shape `DaemonStatus`](#shape-daemonstatus)
  - [Shape `DataStatus`](#shape-datastatus)
  - [Shape `EnvVar`](#shape-envvar)
  - [Shape `Envelope`](#shape-envelope)
  - [Shape `EnvelopeField`](#shape-envelopefield)
  - [Shape `EnvelopeRange`](#shape-enveloperange)
  - [Shape `Event`](#shape-event)
  - [Shape `EventType`](#shape-eventtype)
  - [Shape `GitHubStatus`](#shape-githubstatus)
  - [Shape `HostLimits`](#shape-hostlimits)
  - [Shape `IPv6Status`](#shape-ipv6status)
  - [Shape `Limit`](#shape-limit)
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
  - [Shape `Reason`](#shape-reason)
  - [Shape `RulesStatus`](#shape-rulesstatus)
  - [Shape `Runner`](#shape-runner)
  - [Shape `RunnerAnswer`](#shape-runneranswer)
  - [Shape `RunnerList`](#shape-runnerlist)
  - [Shape `RunnerRequest`](#shape-runnerrequest)
  - [Shape `RunnerState`](#shape-runnerstate)
  - [Shape `Section`](#shape-section)
  - [Shape `SectionAnswer`](#shape-sectionanswer)
  - [Shape `SectionApplies`](#shape-sectionapplies)
  - [Shape `SectionProblem`](#shape-sectionproblem)
  - [Shape `SectionRefusal`](#shape-sectionrefusal)
  - [Shape `SectionState`](#shape-sectionstate)
  - [Shape `SectionStatus`](#shape-sectionstatus)
  - [Shape `Status`](#shape-status)
  - [Shape `Upstream`](#shape-upstream)
  - [Shape `Usage`](#shape-usage)
  - [Shape `imagePull`](#shape-imagepull)

## Overview

The API a runner host serves to the control plane over the link it opened.

## Shared concepts

### The error envelope

An error is answered by one JSON object. A script needs three of its members\:

- `code` says what is wrong. Go by it, and never by the words of `message`, which can change.
- `remediation` says what to do.
- `retry_after_ms`, where it is there, says how many milliseconds to wait before you try again.

A write can have run although its answer is an error, such as `outcome_unknown` or `internal_error`. Only a code with `no_effect`, which the table of all codes lists under "No effect", says that this request did nothing. After any other code, read what is there now before you write again, or send the write again in the way that "Sending a write again" describes.

The rest of this part is for whoever writes a client.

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

A known member present as `null` breaks its rule, and an unknown member is ignored, `null` or not. `internal_error` carries the message `internal error` and no optional member. The binder answers `internal_not_run` (500, `no_effect`) for a failure it knows had no effect, such as a reader's or a store lookup's panic before the handler ran, or an admission its row cannot take, so `internal_error` always means the request may have run. On a `Keyed` row, a panic while the request is read into the row's types is settled with the run, and answers `outcome_unknown` unless settlement finds a record of the run's credential and request ([Idempotency](https://github.com/cplieger/go/blob/dev/httpwire/docs/binder.md#idempotency)). [Answers and errors](https://github.com/cplieger/go/blob/dev/httpwire/docs/binder.md#answers-and-errors), in the server's guide, says when the server answers one code in place of another. No member carries another service's text\: a handler words a reason itself, in `message`, a `reason` or a typed `detail`, from facts it checked.

A refusal sent as written before the binder reads a `Keyed` row's idempotency slot carries `pre_lookup` in the document's `x-error-codes`\: it reports nothing about the key, so a resend under the same key may run. Whether the request had an effect is `no_effect`'s alone, which a `pre_lookup` code may lack, such as a guard's throttle that still counts the request. A `Keyed` row's own code is never `pre_lookup`.

`outcome_unknown` (502) answers a write whose effect is not known\: it may have run. A client sends an operation whose `x-resend` is `key` or `tag` again by itself, as "Sending a write again" says; of any other, and when that time is over, the person reads the result before sending it again. A row's union holds it exactly when the row can answer it. On a `Keyed` row the binder answers it to a run whose outcome the store does not establish, and a resend under the key replays the record that run committed or runs once more; it is httpwire's own code, never kept from a handler. Any other write answers it through an `Owners` mapping that sends a store's unknown-commit error to it. A row that records an outside write's state answers a success naming that state, and `outcome_unknown` only when nobody knows whether that record was saved.

`action_unresolved` (409, `no_effect`) is a handler's refusal of a press while an earlier act on the same object has no settled outcome (app API layer guide 4.7); httpwire never answers it on its own. Its detail, `ActionUnresolved` in Go, carries `action_id`, the row that holds that act's state, and `since`, the time of the press it waits on. The code has no fixed delay\: an answer carries `retry_after_ms` and `Retry-After` when the handler sets `Error.RetryAfter` to the time left in the act's bound. An app's catalog set may give it other words but not another detail type. A `Keyed` row keeps it only without `retry_after_ms`, and a resend under the key then replays it. With a wait, the same key runs again.

### The wire version

Every answer carries `Wire-Version`, the API's version as two numbers such as `3.4`, whatever a handler set. The first number grows when a client built for the version before can no longer rely on the API, and the second when something is added. So a client built for 3.4 works with 3.4 and every later 3 version, and neither with 3.3 nor with 4.0. A corrected text raises neither number. The row `document.version`, where the API serves it, answers the same number as JSON without a sign-in.

A write may name in `Wire-Version` the version its client was built for, and a `Keyed` write must. A version this API does not serve answers `wire_mismatch` (409), and so do a `Keyed` write naming none, a value that is no version, and two values that differ. Any other write naming none passes, whatever version the API has. The binder answers `wire_mismatch` before any handler, so it says that this request did nothing, and a client reads it with `no_effect` and `pre_lookup` whatever the document says. Any other answer to a write whose client this API does not serve is unknown to that client.

A `Keyed` write sent again gets its kept answer after an update of the server too, also from a version that no longer serves its client, and that answer carries the `Wire-Version` the request names. The version is part of what makes two requests the same, so a client built for 3.5 or 4.0 never gets an answer kept for one built for 3.4, which it may not be able to read. A `Keyed` write for a version this API does not serve is refused only once its key's lookup found no kept answer, so what the lookup itself refuses comes first. The refusal says nothing about an earlier request with the same key.

### Request ids

`X-Request-Id` goes both ways. An API answers with its context's id when that is valid, else the request's first `X-Request-Id` when that is valid, else a fresh one; a `Keyed` row's request always gets a fresh one, never the inbound one. A refusal written in front of the APIs, as `ListenerResponder` writes one, or by `Catalog.WriteError` outside an API reads no inbound header\: its id is the context's when valid, else the valid id the response already holds when it holds only one, else a fresh one. Every answer's `X-Request-Id` is this request's id, whatever a handler set, and a refusal's `request_id` is the same id, except that a replayed answer's body keeps the first request's.

### Request bodies

A row takes no request body, a JSON body or a bytes body of the media types its operation's `requestBody` lists. A bytes body is required\: an empty one answers `bad_body` (400) before the handler runs. One sent as another media type, or with two `Content-Type` field lines, answers `unsupported_media_type` (415); one declaring a length over the row's cap answers `body_too_large` (413) before the handler runs, and one that passes the cap while the handler reads it `upload_over_cap` (413, which may have run).

A JSON body is sent with `Content-Type: application/json` (a charset, if given, is `utf-8`); anything else answers `unsupported_media_type` (415). It must be one JSON value of UTF-8 text naming no member twice ([RFC 8259](https://www.rfc-editor.org/rfc/rfc8259) sections 4 and 8\: an unpaired surrogate escape is refused too), else `bad_body`; a Unicode noncharacter, literal or escaped, is admitted as sent. It is then decoded into the row's type, which admits no member the type does not declare, and a refusal there answers `invalid_body` (400). No answer repeats a name the sender made up\: an unknown member answers `unknown` at the object that holds it, and the `message` lists up to 20 of the names one such object takes, the body itself before any object in it, and an entry of a map under a key the server did not understand is named by its place in the body, `labels[#3]` for the third. A path value outside its type answers `invalid_path` (404). A query that breaks its row's types answers `bad_query` (400). An unknown parameter is not repeated either\: the `message` lists the ones the row takes. Its `fields` hold at most 100 entries, one for each refused parameter or item whose path the envelope can carry, and fewer when the envelope's byte bound needs it. On a row that declares a query, a query string that does not parse answers `bad_query` with no `fields`.

### Sending a write again

A connection can break after the server ran a write and before its answer arrives, so the client does not know whether the write happened. `x-resend` on each operation that writes says in `by` how a client sends the write again on its own\:

- `key`\: the operation takes an `Idempotency-Key`. The client sends the request again with the same key until half of the window in `x-idempotency` has passed.
- `tag`\: the operation is a `PUT` or a `DELETE` under `If-Match` that takes JSON or no body and asks for a sign-in or a key. The client sends the request again with the same tag for up to 2 minutes.
- `never`\: the client does not send the write again on its own.

The time counts from the first sending. Every sending is the same request\: the same path, query, `Wire-Version` and headers of the operation, the same bytes of the body, and the same key or tag. It comes from the same sign-in or API key, whose cookie or secret may have been renewed in between. The client waits 1 second before the second sending and doubles the wait each time. Where an answer gives a longer `retry_after_ms`, it waits that long. It looks at the time right before each sending, and a wait that would last longer than the time that is left ends the write. A computer that slept can have two clocks that disagree, so the client goes by the one that says more time has passed.

The server runs such a write at most once. A repeat gets a success as the first sending did\: under a key the kept answer, under a tag one with the tag that the thing has now. A `DELETE` that is sent again under its tag gets the code in `gone`. The server knows a repeat under a tag only while no later write changed the thing\: after one, it answers `stale_version`.

What came back says what the client does next with a write of `key` or `tag`\:

- No answer within the client's own limit, such as 30 seconds, an answer that breaks off, a 502, 503 or 504 that is no error envelope, or `outcome_unknown`\: it sends the write again.
- `idempotency_in_flight`, `store_unavailable`, or a 429 or 503 whose code has both `no_effect` and `pre_lookup`\: it sends the write again. These are about the server at this moment. A refusal of the app's own, such as a full queue, is an answer and ends the write.
- A success that the operation declares\: the write is done.
- The code that `x-resend` names in `gone`, on a `DELETE` that was sent before\: the thing is not there, so the write is done. On the first sending it is a refusal as any other.
- Any other refusal ends the write, and the client shows what it names. `action_unresolved` is one\: it names an act that is still going on.
- Anything else ends the write too, such as a redirect or a web page that a proxy sent. The client follows no redirect.

A write that ended without a success, or whose time is over, did nothing only if every sending got a refusal with `no_effect` other than `idempotency_in_flight`. The client then shows the last one. In every other case the write may have run\: the client says so, and reads what is there now. The same holds for a write of `never` after its one sending.

### Streams and live lists

A `Stream` row answers `text/event-stream`, the [server-sent events](https://html.spec.whatwg.org/multipage/server-sent-events.html) format. Its operation's 200 lists each event it sends under `x-events`, with the event's name and the schema of its `data`, one JSON value. httpwire does not write or check an event\: the server's publisher keeps each event's `data` within its schema's bounds and writes its sets sorted by wire text, repeats dropped.

A page learns that a list changed by the list's version. Every 2xx, 404 and 410 of a read that names lists (`x-changes`) carries `List-Version`, an [RFC 9651](https://www.rfc-editor.org/rfc/rfc9651) dictionary with the version of each, such as `tasks="7KQ2M9XW4RTB.41"`, taken before the rows were read. `lists.live` says at which version each list the client asks for is\: when the stream opens, after each change, and at least every 15 seconds. `lists.now` answers the same once. A client compares the two versions, and reads the list again when they differ. The part of a version before the first dot names the run of the server. When a read has another one than the last word of the stream, that stream leads to a server that is gone, and the client opens a new one. A version says nothing else, and the higher of two is not the newer one. A list missing from what they say may not be read by the caller.

### Caching, waits and HTTP versions

Every answer carries `Cache-Control: no-store`, refusals, replays and bodiless answers included, whatever a handler set; a stream its producer writes carries `Cache-Control: no-store, no-transform`, so no compliant proxy transforms its events; one may still buffer them.

A refusal that carries a wait carries `Retry-After` in whole seconds, rounded up; the envelope's `retry_after_ms` gives the wait in milliseconds, rounded up. Every 429 has one. A `Retry-After` set in front of the server's writer, such as by a listener-wide rate limiter, can come with no `retry_after_ms`. The server's guide, [Answers and errors](https://github.com/cplieger/go/blob/dev/httpwire/docs/binder.md#answers-and-errors), says when a refusal carries a wait.

A row may also take request headers of its own, each an `in: header` parameter of its operation. A header name matches in any case. Each takes one value, and a required one missing, one sent twice, or a value outside its schema answers `bad_header` (400) with no `fields`, since a header name is never a field path. A header the server's sign-in check reads is an `in: header` parameter too, and that check refuses it with a code of its own in the operation's `x-error-codes`. Where only some callers send it, `x-principal-kinds` names them\: a sign-in session, an API key, or both. No row takes `Wire-Version`, `Wire-Passive`, `Account-Expect`, `X-Request-Id`, `Idempotency-Key`, `If-Match`, `If-None-Match`, a credential, body framing or connection header, or `Client-Version` as its own.

A client sends `Wire-Passive: ?1` on a read it starts on its own, such as reading a list again because it changed, so the server counts the read as a poll, not as the person's activity. The first read when a view opens and a read the person asks for carry none. Only `?1` marks a read passive; the app's guard decides what counts as activity. Every row accepts it, and it changes nothing in the answer.

A `Raw` row answers over HTTP/1.1 or HTTP/2 only\: an HTTP/1.0 request to one answers `http11_required` (426, `no_effect` and `pre_lookup`) with `Upgrade: HTTP/1.1` and `Connection: Upgrade, close`, since HTTP/1.0 reads a closed connection as the answer's end and a cut download would read as whole. Every other row serves HTTP/1.0.

### How the TypeScript client reads an answer

`clientRequest` answers by the first of these rules that applies, and a failure is returned, never thrown.

#### Rule 1

`invalid`, with nothing sent\: an `undefined` spec; a spec whose method and path, as URL parsing resolves it with its dot segments, do not match its `route` (a HEAD matches its GET row's route, each `{name}` one non-empty segment, the path on the page's origin without userinfo); an `answers` status outside 2xx, `ifNoneMatch` on a method other than GET, a header `Headers` refuses, one named twice in any case, or one the transport sets; `replay` on a GET or HEAD, beside `setsAccount` or `ifNoneMatch`, or with a bytes body or answer; a `wire` that is not 16 lowercase hex digits; and an `opts.expect` that is no sf-string.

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

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`auth_https_required`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 429 Too Many Requests | [`held_limit`](#errors) |
| 500 Internal Server Error | [`streaming_unsupported`](#errors), [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`waiting_for_section`](#errors), [`starting`](#errors) |

## Area `images`

The images of the profiles.

### `POST /images/pull` images.pull

Look for a newer image

Has the host ask the registry for the profile's image now, and pull one that is newer. It answers at once, and the profile's status says when the check has ended. The request is authenticated by the listener that admitted the host's link.

Access\: public\: no credential

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`imagePull`](#shape-imagepull)

Parameters of images.pull

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of images.pull

| Status | Answer |
| --- | --- |
| 204 No Content | no body |

Errors of images.pull

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`auth_https_required`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`unknown_profile`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`waiting_for_section`](#errors), [`starting`](#errors) |

## Area `probe`

The egress probe, which checks what the host's jobs can reach.

### `POST /probe/run` probe.run

Run the egress probe

Runs the egress probe after any run in progress ends. The request is authenticated by the listener that admitted the host's link.

Access\: public\: no credential

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of probe.run

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of probe.run

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`ProbeReport`](#shape-probereport) |

Errors of probe.run

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`auth_https_required`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`probe_cancelled`](#errors), [`wire_mismatch`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`waiting_for_section`](#errors), [`starting`](#errors) |
| 504 Gateway Timeout | [`probe_timeout`](#errors) |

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

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`auth_https_required`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`waiting_for_section`](#errors), [`starting`](#errors) |

### `DELETE /runners/{name}` runners.delete

Remove a runner

Stops and removes the runner's container and its record; with `diag`, answers its `_diag` tar first, or 204 when it has none. The request is authenticated by the listener that admitted the host's link.

Access\: public\: no credential

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Parameters of runners.delete

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `name` | path | yes | string | `1` to `64` bytes | |
| `diag` | query | no | boolean | | |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of runners.delete

| Status | Answer |
| --- | --- |
| 200 OK | bytes of `application/x-tar` |
| 204 No Content | no body |

Errors of runners.delete

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`idempotency_key_unsupported`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`auth_https_required`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors) |
| 426 Upgrade Required | [`http11_required`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`waiting_for_section`](#errors), [`starting`](#errors) |

### `POST /runners/launch` runners.launch

Launch a runner

Records the runner and answers at once; a runner the host already holds answers its record. The request is authenticated by the listener that admitted the host's link.

Access\: public\: no credential

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`RunnerRequest`](#shape-runnerrequest)

Parameters of runners.launch

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of runners.launch

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`RunnerAnswer`](#shape-runneranswer) |

Reasons of runners.launch

| Code | Reasons |
| --- | --- |
| `not_ready` | `pulling`, `image_missing`, `refused`, `data_full`, `egress_change_pending`, `egress_change_failed`, `restart_pending`, `own_address_unknown`, `stopping`, `other_architecture`, `disk_limit_unsupported`, `swap_limit_unsupported`, and reasons not listed here |

Errors of runners.launch

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`profile_refused`](#errors), [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`auth_https_required`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`unknown_profile`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`not_ready`](#errors), [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`waiting_for_section`](#errors), [`starting`](#errors) |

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

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`bad_query`](#errors), [`idempotency_key_unsupported`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`auth_https_required`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`unknown_runner`](#errors), [`invalid_path`](#errors), [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 426 Upgrade Required | [`http11_required`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`waiting_for_section`](#errors), [`starting`](#errors) |

## Area `section`

The host's section of the control plane's settings, which the host checks, writes and applies.

### `POST /section/deliver` section.deliver

Deliver the host's section

Checks the section, writes it and applies it, answering how. The request is authenticated by the listener that admitted the host's link.

Access\: public\: no credential

After a lost answer\: [`x-resend`](#sending-a-write-again) no client sends it again by itself

Request body\: JSON [`Section`](#shape-section)

Parameters of section.deliver

| Name | In | Required | Type | Constraints | Description |
| --- | --- | --- | --- | --- | --- |
| `Wire-Version` | header | no | string | `3` to `13` characters; pattern `"^[1-9][0-9]{0,5}\\.(?:0\|[1-9][0-9]{0,5})$"` | |
| `Account-Expect` | header | no | string | at least `2` characters; pattern `"^[\\x20-\\x7E]*$"` | The account the request was built for, as an RFC 9651 String\: the Account-Hint of the answer the screen was built from, "" signed out. Required on a write by a signed-in session; a write with no principal may omit it. A request authenticated by anything but a session must omit it. A malformed value, or one naming another account, is refused account\_mismatch. |

Answers of section.deliver

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`SectionAnswer`](#shape-sectionanswer) |

Errors of section.deliver

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`invalid_body`](#errors), [`bad_body`](#errors), [`idempotency_key_unsupported`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`auth_https_required`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 409 Conflict | [`wire_mismatch`](#errors) |
| 413 Request Entity Too Large | [`body_too_large`](#errors) |
| 415 Unsupported Media Type | [`unsupported_media_type`](#errors) |
| 422 Unprocessable Entity | [`section_refused`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |
| 503 Service Unavailable | [`waiting_for_section`](#errors), [`starting`](#errors), [`applying`](#errors) |

## Area `state`

The host's link, section, limits, profiles and checks.

### `GET /state` state.get

Read the host's status

Answers the host's link, section, limits, profiles and checks. The request is authenticated by the listener that admitted the host's link.

Access\: public\: no credential

Answers of state.get

| Status | Answer |
| --- | --- |
| 200 OK | JSON [`Status`](#shape-status) |

Errors of state.get

| Status | Codes |
| --- | --- |
| 400 Bad Request | [`idempotency_key_unsupported`](#errors), [`non_canonical_path`](#errors), [`forwarded_proto_required`](#errors) |
| 403 Forbidden | [`host_not_allowed`](#errors), [`loopback_only`](#errors), [`auth_https_required`](#errors), [`cross_origin_refused`](#errors) |
| 404 Not Found | [`not_found`](#errors) |
| 405 Method Not Allowed | [`method_not_allowed`](#errors) |
| 500 Internal Server Error | [`internal_error`](#errors), [`internal_not_run`](#errors) |

## Errors

Every error code

| Code | Status | No effect | Before lookup | Adapter | Body | Remediation |
| --- | --- | --- | --- | --- | --- | --- |
| `applying` | 503 | yes | no | | [the error envelope](#the-error-envelope) | Deliver the section again once the host has applied the one before. |
| `auth_https_required` | 403 | yes | yes | | [the error envelope](#the-error-envelope) | This needs HTTPS. |
| `bad_body` | 400 | yes | yes | | [the error envelope](#the-error-envelope) | Fix the request body as the fields describe, then resend it. |
| `bad_query` | 400 | yes | no | | [the error envelope](#the-error-envelope) | Fix the query parameters as the fields describe, then resend the request. |
| `body_too_large` | 413 | yes | yes | | [the error envelope](#the-error-envelope) | Send a smaller request body. |
| `cross_origin_refused` | 403 | yes | yes | | [the error envelope](#the-error-envelope) | Send the request from a page served by this server's own origin. |
| `forwarded_proto_required` | 400 | yes | yes | | [the error envelope](#the-error-envelope) | Set the proxy to replace X-Forwarded-Proto with the scheme its client used, as exactly one field, and to take credentials only over its client's HTTPS. |
| `held_limit` | 429 | yes | yes | | [the error envelope](#the-error-envelope) | Wait for an open request or stream to end, then retry. |
| `host_not_allowed` | 403 | yes | yes | | [the error envelope](#the-error-envelope) | Use one of the server's configured host names. |
| `http11_required` | 426 | yes | yes | | [the error envelope](#the-error-envelope) | Retry over HTTP/1.1 or HTTP/2. |
| `idempotency_key_unsupported` | 400 | yes | yes | | [the error envelope](#the-error-envelope) | Resend without the Idempotency-Key header; this endpoint does not take one. |
| `internal_error` | 500 | no | no | | [the error envelope](#the-error-envelope) | The request may have run\: check its result before sending it again; if it fails again, report its request id. |
| `internal_not_run` | 500 | yes | yes | | [the error envelope](#the-error-envelope) | The server failed before running the request, and nothing ran. Retry it; if it fails again, report its request id. |
| `invalid_body` | 400 | yes | no | | [the error envelope](#the-error-envelope) | Fix the fields the error names, then send the request again. |
| `invalid_path` | 404 | yes | no | | [the error envelope](#the-error-envelope) | Check the path's values; nothing is served at them. |
| `loopback_only` | 403 | yes | yes | | [the error envelope](#the-error-envelope) | Call this endpoint from the server's own host. |
| `method_not_allowed` | 405 | no | no | | [the error envelope](#the-error-envelope) | Resend with a method the Allow header lists. |
| `non_canonical_path` | 400 | yes | yes | | [the error envelope](#the-error-envelope) | Resend the path exactly as the API documents it, with no empty, "." or ".." segment, written or percent-encoded, no percent-encoded "/" or "\\" inside a segment, and every byte but a letter, a digit and -.\_\~\!\$\&'()\*+,;=\:\@ percent-encoded. |
| `not_found` | 404 | yes | no | | [the error envelope](#the-error-envelope) | Check the path; nothing is served at it. |
| `not_ready` | 409 | yes | no | | [the error envelope](#the-error-envelope) | Retry once the host reports the profile ready; the reason says what it waits for. |
| `probe_cancelled` | 409 | yes | no | | [the error envelope](#the-error-envelope) | Run the probe again under the host's current policy. |
| `probe_timeout` | 504 | yes | no | | [the error envelope](#the-error-envelope) | Run the probe again. |
| `profile_refused` | 403 | yes | no | | [the error envelope](#the-error-envelope) | List this host in the profile, or start the runner on a host the profile lists. |
| `section_refused` | 422 | yes | no | | [the error envelope](#the-error-envelope) | Fix each field the refusal names, then deliver the section again. |
| `starting` | 503 | yes | no | | [the error envelope](#the-error-envelope) | Retry once the host has brought its section up. |
| `streaming_unsupported` | 500 | no | no | | [the error envelope](#the-error-envelope) | Report the request id to the server's operator; the server cannot stream events through its response writer. |
| `unknown_profile` | 404 | yes | no | | [the error envelope](#the-error-envelope) | Deliver a section that defines the profile before starting a runner of it. |
| `unknown_runner` | 404 | yes | no | | [the error envelope](#the-error-envelope) | List the host's runners and name one it holds. |
| `unsupported_media_type` | 415 | yes | yes | | [the error envelope](#the-error-envelope) | Send the body as JSON, with Content-Type\: application/json. |
| `waiting_for_section` | 503 | yes | no | | [the error envelope](#the-error-envelope) | Deliver the host its section first. |
| `wire_mismatch` | 409 | yes | yes | | [the error envelope](#the-error-envelope) | Reload the page, or update the program\: it was built for a version of the API this server does not have. |

## Shapes

### Shape `Agent`

A member not listed here is refused.

Members of Agent

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `env` | array of [`EnvVar`](#shape-envvar) or null | yes | |

### Shape `CallErrors`

An answer may carry members not listed here; a client ignores them.

Members of CallErrors

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `call` | string | yes | |
| `count` | integer | yes | `0` to `9007199254740991` |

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

### Shape `Envelope`

An answer may carry members not listed here; a client ignores them.

Members of Envelope

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `code` | string | yes | |
| `detail` | any JSON value | no | |
| `fields` | array of [`EnvelopeField`](#shape-envelopefield) | no | |
| `message` | string | yes | |
| `reason` | string | no | |
| `remediation` | string | yes | |
| `request_id` | string | yes | |
| `retry_after_ms` | integer | no | `0` to `9007199254740991` |
| `upstream` | [`Upstream`](#shape-upstream) | no | |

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
| `time` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `type` | [`EventType`](#shape-eventtype) | yes | |

### Shape `EventType`

Type\: one of `"runner"`, `"heartbeat"`, `"restarting"`, or a value a later version adds

### Shape `GitHubStatus`

An answer may carry members not listed here; a client ignores them.

Members of GitHubStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `addresses` | integer | yes | `0` to `9007199254740991` |
| `domains_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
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
| `unenforced` | array of [`Limit`](#shape-limit) | no | |

### Shape `IPv6Status`

An answer may carry members not listed here; a client ignores them.

Members of IPv6Status

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `prefix` | string | no | |
| `reason` | string | no | |

### Shape `Limit`

Type\: one of `"pids"`, `"swap"`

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
| `at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `error` | string | yes | |

### Shape `LinkStatus`

An answer may carry members not listed here; a client ignores them.

Members of LinkStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `certificate_not_after` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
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
| `ended_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `instance_id` | string | yes | |
| `proven` | boolean | yes | |
| `started_at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `unproven` | string | no | |

### Shape `ProfileStatus`

An answer may carry members not listed here; a client ignores them.

Members of ProfileStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `checked_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `detail` | string | no | |
| `digest` | string | no | |
| `failed_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `failure` | string | no | |
| `failures` | integer | yes | `0` to `9007199254740991` |
| `image` | string | yes | |
| `image_id` | string | no | |
| `name` | string | yes | |
| `ready` | boolean | yes | |
| `reason` | [`Reason`](#shape-reason) | no | |
| `runner` | string | no | |

### Shape `RangeUnit`

Type\: one of `"value"`, `"characters"`, `"bytes"`, `"items"`

### Shape `Reason`

Type\: one of `"pulling"`, `"image_missing"`, `"refused"`, `"data_full"`, `"egress_change_pending"`, `"egress_change_failed"`, `"restart_pending"`, `"own_address_unknown"`, `"stopping"`, `"other_architecture"`, `"disk_limit_unsupported"`, `"swap_limit_unsupported"`, or a value a later version adds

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
| `exited_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `image` | string | no | |
| `limits` | [`Limits`](#shape-limits) | yes | |
| `name` | string | yes | |
| `oom_killed` | boolean | yes | |
| `orphans` | array of string | no | |
| `profile` | string | yes | |
| `ran_ms` | integer | no | `0` to `9007199254740991` |
| `reason` | string | no | |
| `removed_by` | string | no | |
| `runner_id` | integer | yes | `0` to `9007199254740991` |
| `scope` | string | yes | |
| `started_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `state` | [`RunnerState`](#shape-runnerstate) | yes | |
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

### Shape `RunnerState`

Type\: one of `"creating"`, `"starting"`, `"running"`, `"exited"`, `"failed"`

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
| `applies` | [`SectionApplies`](#shape-sectionapplies) | yes | |
| `detail` | string | no | |
| `hash` | string | yes | |
| `waiting` | array of string | no | |

### Shape `SectionApplies`

Type\: one of `"applied"`, `"pending_drain"`, `"pending_restart"`, `"failed"`, or a value a later version adds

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
| `at` | string | yes | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `errors` | array of [`SectionProblem`](#shape-sectionproblem) or null | yes | |
| `hash` | string | yes | |

### Shape `SectionState`

Type\: one of `"waiting_for_section"`, `"applied"`, `"section_refused"`, `"egress_change_pending"`, `"restart_pending"`, `"egress_change_failed"`

### Shape `SectionStatus`

An answer may carry members not listed here; a client ignores them.

Members of SectionStatus

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `failed_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `failure` | string | no | |
| `hash` | string | no | |
| `pending_hash` | string | no | |
| `pending_revision` | integer | no | `0` to `9007199254740991` |
| `refused` | [`SectionRefusal`](#shape-sectionrefusal) | no | |
| `retry_at` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
| `revision` | integer | no | `0` to `9007199254740991` |
| `save_failures` | integer | no | `0` to `9007199254740991` |
| `state` | [`SectionState`](#shape-sectionstate) | yes | |
| `waiting` | array of string | no | |

### Shape `Status`

An answer may carry members not listed here; a client ignores them.

Members of Status

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `architecture` | string | no | |
| `ceiling` | [`Ceiling`](#shape-ceiling) | yes | |
| `daemon` | [`DaemonStatus`](#shape-daemonstatus) | yes | |
| `data` | [`DataStatus`](#shape-datastatus) | yes | |
| `dns` | [`DNSStatus`](#shape-dnsstatus) | yes | |
| `docker_errors` | array of [`CallErrors`](#shape-callerrors) or null | yes | |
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
| `probe_running_until` | string | no | at most `35` characters; pattern `"^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\\.[0-9]{1,9})?(?:Z\|[+-][0-9]{2}:[0-9]{2})$"`; format `"date-time"` |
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

### Shape `imagePull`

A member not listed here is refused.

Members of imagePull

| Member | Type | Required | Constraints |
| --- | --- | --- | --- |
| `profile` | string | yes | |

Generated by wiregen from the OpenAPI document of version `2.0`.
