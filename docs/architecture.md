# Architecture

How `ff3` works inside, and the reasons that the code alone does not show. For building, testing and extending it, see
[Development](development.md). What users can rely on is described in the [Reference](reference.md).

- [The way of a call](#the-way-of-a-call)
- [Layers](#layers)
- [Generated code](#generated-code)
- [Names](#names)
- [Settings and flags](#settings-and-flags)
- [Checks before sending](#checks-before-sending)
- [Connection](#connection)
- [Answers and errors](#answers-and-errors)
- [Batch](#batch)
- [Secrets](#secrets)
- [Tests](#tests)
- [Deliberate limits](#deliberate-limits)

## The way of a call

`echo '{"name": "Food"}' | ff3 categories store` passes these steps:

```mermaid
sequenceDiagram
    participant M as cmd/ff3
    participant C as compose
    participant H as handler
    participant D as domain
    participant A as adapter/firefly
    participant F as Firefly III
    M->>C: RunCLI(arguments, environment, streams)
    C->>C: LoadCLI: global settings, command name
    C->>D: Operations()
    D->>A: Operations()
    A-->>C: 248 descriptions from the generated table
    C->>H: FireflySpecs: groups, verbs, flags
    C->>C: LoadOperation: verb, flags, arguments
    C->>H: run the command
    H->>D: Check, then Validate for every input
    D->>A: Check, Validate
    H->>D: Call
    D->>A: Call
    A->>F: POST /api/v1/categories
    F-->>A: 200, JSON
    A-->>H: result: kind and body
    H-->>M: JSON on standard output, or an error
    M->>M: error to exit code
```

`RunCLI` in `cmd/internal/compose/run.go` is the best place to start reading. It gets everything that belongs to the
process as a parameter (arguments, environment, files, streams), so tests run the whole program without a process.

The adapter is always created, also for `ff3 version` and `ff3 help`, which need no server. Its constructor therefore
cannot fail. `Check` reports a missing address or token, and only commands that call the API ask for it.

## Layers

[Layout](development.md#layout) lists the packages, [Layer rules](development.md#layer-rules) what each may import.
This is what each of them knows about a call:

| Package | Knows | Does not know |
| --- | --- | --- |
| `cmd/internal/compose/config` | Flags, environment variables, config file | What an operation does |
| `internal/cli` | Commands, help, reading of inputs | Firefly III |
| `internal/handler` | Names of the commands, inputs, output, wording of the errors | HTTP, the generated types |
| `internal/domain` | The port | Command line, HTTP |
| `internal/port` | Operations, results and kinds of errors | Status codes, content types, headers |
| `internal/adapter/firefly` | HTTP, the generated types, the body check | Command names, exit codes |

The port, `FireflyAPI`, has four methods: `Operations`, `Check`, `Validate` and `Call`. `Validate` does everything that
`Call` does except sending. The handler needs it to check all inputs before the first request. `Call` checks again,
which is cheap and spares the port a type for a prepared request.

HTTP stays in the adapter: an answer crosses the port as one of three result kinds or as one of the error kinds in
`internal/port/firefly_errors.go`. A new kind of error needs a sentinel there, a case in `statusKind` (`outcome.go`)
and a word in `answerKind` (`firefly_errors.go` of the handler).

`internal/domain` passes calls on and adds nothing, because the business logic is in Firefly III. The layer keeps
the direction from handler to domain to port the same for every component.

## Generated code

`make generate` runs oapi-codegen twice on `api/firefly-iii/v1.yaml` with `overlay.yaml` applied. It runs twice because
the second run replaces the template of the client with a template of this repository.

| Output in `internal/adapter/firefly/client` | Configuration | Content |
| --- | --- | --- |
| `api.gen.go` | `client.yaml` | Models, `Params` structs, a client with one method per operation |
| `operations.gen.go` | `operations.yaml`, `operations.tmpl` | The table of operations: `Bindings()` |

`overlay.yaml` corrects the API description where the server differs. [API differences](firefly-iii-api.md) has the
evidence for every correction and the rules for writing one.

### The table of operations

`Bindings()` returns a constructor per operation ID. It creates the typed variables for the path arguments, the `Params`
struct and the body, and a function that passes them to the method of the client. Next to them stands what the
command line needs from the API description: summary, parameters, enum values and content types.

`binding.go` in the adapter fills these variables by reflection, one implementation for all operations. The generated
table contains no logic; `TestNoLogic` fails if the template adds a statement such as `if`.

The table is generated because code written by hand for 248 operations would be the same lines again and again, which
the linters `dupl` and `funlen` refuse. The API description is not read at run time, so the
types are checked when `ff3` is built.

### Types that differ from the description

- Dates, UUIDs, e-mail addresses and embedded JSON are plain strings (`type-mapping` in both configurations). Firefly
  III accepts more than the description says, for example the date `2026-07-01` in a field of the format `date-time`.
  A Go type for dates would refuse it.
- The client that parses answers is not generated, because answers are passed on unread. The template that takes its
  place, `no-client-with-responses.tmpl`, must contain text: an empty one does not replace the built-in template.

The models stay in the adapter. In the port they would tie the domain to the API, and oapi-codegen cannot put models and
client into different packages when the references are inside one file.

## Names

`FireflySpecs` in `internal/handler/firefly_names.go` derives all names, and `ff3 help` is built from them.

- The group is the first part of the path after `/v1`: `/v1/accounts/{id}` belongs to `accounts`.
- The verb is the operation ID without the noun of the group. The ID is split at its capitals; each singular or plural
  form of the noun is dropped, together with a `by` in front of it. A noun after `without` stays.
- A flag is the name of the query parameter without `[]`, and with `-` for `_`.
- Path parameters become arguments, in the order of the path.

| Operation ID | Group | Verb |
| --- | --- | --- |
| `listTransactionByAccount` | `accounts` | `list-transaction` |
| `storeBudgetLimit` | `budgets` | `store-limit` |
| `listTransactionWithoutBudget` | `budgets` | `list-transaction-without-budget` |
| `getAccountsAC` | `autocomplete` | `get-accounts` |
| `listRuleByGroup` | `rule-groups` | `list-rule` |

The last two need `groupAliases`: some operation IDs use another word for their group, such as `ac` or `group`.

`FireflyVerbOverrides` sets the verb by hand for ten operations. Four of them, those for a single exchange rate and for
the rates of a pair, would otherwise share two names. The others would mislead: `primaryCurrency` sets the primary
currency, so it is `set-primary`.

Other irregular names of the API are kept, for example `autocomplete get-tag` next to `get-accounts`. They neither
collide nor mislead.

`cmd/internal/compose/testdata/commands.golden` lists every command with its flags, operation ID and route. The unit
test `TestGolden` compares it, so a new API description cannot rename a command unnoticed. To keep an old name after a
rename upstream, add an override.

## Settings and flags

Settings and the flags of an operation are loaded one after the other:

1. `config.LoadCLI` reads the global flags, the environment and the config file, and splits off the command name.
   For each setting the flag wins, then the environment variable, then the file.
2. `config.LoadOperation` parses the rest once the operations are known, because their flags come from the generated
   table. It returns a `cli.Invocation`, a plain struct.

Both are in the config package, because the [layer rules](development.md#layer-rules) allow `flag` only there.

The flags of an operation have no environment variable and no name in the config file. A forgotten `FIREFLY_LIMIT` would
silently change every request.

`LoadOperation` reports the first mistake in this order: unknown verb, flag syntax, `--print-fields` with other
arguments, a flag given twice, `--batch` where it is not supported, arguments, required flags. All of it happens before
the settings are checked, so a wrong command is reported even without a server address.

The flag package stops at the first argument, so a later flag would be taken for an argument or a file name.
`checkExtra` therefore refuses every argument that begins with a dash, except `-` alone, unless `--` ended the flags.
The error says "flags go before arguments" only if moving the flag would make the command right.

## Checks before sending

What Firefly III would misunderstand or silently ignore is refused with exit code 2. What it reports itself is left to
the server. The adapter checks in this order (`binding.go`, `body.go`, `duplicates.go`):

| Part | Refused | Reason |
| --- | --- | --- |
| Path | Empty, `.` and `..`; the wrong type | `budgets/3/limits/..` would be the budget itself |
| Query names | Unknown; required and missing | In a batch the names come from the user |
| Query values | Empty or only spaces; the wrong type; not in the enum | The server drops an empty filter and returns everything |
| Body | No or more than one JSON value, then duplicate fields, unknown fields, wrong types, values outside an enum | See below |

- Unknown fields are refused because Firefly III ignores them: with `nmae` for `name`, an update would report success
  and change nothing. All unknown fields are reported at once.
- Duplicate fields are refused because the server applies only the last one, which may not be the one the reader of the
  file sees.
- `null` passes in every field below the top. The server decides whether it accepts it.
- The bytes of the input are sent unchanged. Encoding the checked value again would lose an explicit `null`.

Not checked:

- Required body fields, because [the lists in the API description are wrong](firefly-iii-api.md#required-fields) for
  several operations.
- Formats such as dates.
- Path values against their enum. The server knows names that the description lacks, for example
  `configuration.enable_exchange_rates` for `configuration get-single`.

`shape.go` derives the output of `--print-fields` from the same Go types that the body check uses, so a field that is
printed is also accepted.

A normal call reads all JSON inputs and checks them before it sends the first one, so a mistake in the third file does
not leave two objects behind. An upload is streamed instead. Its first bytes are read before the request starts, so
that an unreadable file sends nothing.

## Connection

`api.go` builds the HTTP client and the headers.

- Redirects are not followed, because the token could go to another host. The user gets the hint to check
  `FIREFLY_URL`.
- Proxy variables are ignored. Only the main may read the environment, and there is no setting for a proxy.
- The timeout applies separately to connecting, the TLS handshake, the wait for an answer and each pause while the body
  is read. A limit for the whole call would break long downloads. Sending has no limit; Ctrl+C ends it.
- `Accept` lists the JSON types first and always contains `application/json`. Otherwise Firefly III answers errors with
  a redirect to a web page.
- Every POST and PUT has a `Content-Type`, even without a body. Firefly III answers 415 without it.

The context of a call lives until the handler closes the body of the result, so the timeout and Ctrl+C still work during
a download. The first signal cancels the context, and a second one ends the process at once.

## Answers and errors

`outcome.go` turns an answer into a result or an error of the port, and the handler turns that into output:

| Answer | Port | Batch `kind` | Exit code |
| --- | --- | --- | --- |
| 2xx, empty | `ResultEmpty` | `empty` | 0 |
| 2xx, JSON | `ResultJSON` | `json` | 0 |
| 2xx, another type that the operation declares | `ResultBinary` | `binary` | 0 |
| 2xx, anything else | `ErrUnexpected`, `UnexpectedFormat` | `unexpected` | 1 |
| 3xx | `ErrRedirected` | `redirected` | 1 |
| 400, 422 | `ErrRejected`, with the messages per field | `rejected` | 1 |
| 401 | `ErrUnauthorized` | `unauthorized` | 1 |
| 403 | `ErrForbidden` | `forbidden` | 1 |
| 404 | `ErrNotFound` | `not-found` | 1 |
| 5xx | `ErrServer` | `server` | 1 |
| Other status | `ErrUnexpected` | `unexpected` | 1 |
| No complete answer | `ErrTransport` | `transport` | 1 |
| Not sent: check failed | `ErrInvalidRequest` | `invalid-request` | 2, in a batch 1 |
| Not sent: settings | `ErrNotConfigured` | none, the batch does not start | 2 |

- The kind of the result comes from the answer and not from the API description. A 2xx answer without a content type
  counts as JSON if it is valid JSON.
- A 2xx answer of a type that the operation does not declare is an error, because it usually comes from another server,
  such as a login page in front of Firefly III.
- "check FIREFLY_TOKEN" appears only if the message of a 401 is exactly `Unauthenticated.`. Other messages with that
  status are about rights.

Exit code 2 belongs to `apperror.ErrUsage` and the errors below it. The main asks `exitcode.Of`; no other package knows
exit codes.

### Damaged JSON

The handler reads a JSON answer completely, up to 64 MiB, and prints it only if it is valid. A half-printed document
would break the next program in the pipe. The error says "the request was applied", because the server had reported
success. It does not quote the answer, which may contain private data.

The check is in the handler because a batch treats the same case differently: there the line stays `ok` and gets an
`error`. Binary answers are copied to the output as they arrive and are not checked.

## Batch

[Batch input](reference.md#batch-input) and [batch output](reference.md#batch-output) describe the format.
`firefly_batch.go` reads a line, checks it, sends it and writes the result before it reads the next line.

- Each line is checked just before it is sent, not all of them first. So the input needs no limit, and a program can
  read a result before it writes the next line.
- A failed line does not stop the batch. Lines are independent, and every line has a result to act on.
- `unknown` stands for every transport error, also for a refused connection, where nothing was sent. The adapter does
  not tell these cases apart, and the safe reading is that the change may have been made.
- An interrupted batch fails even if every line so far is `ok`: the end of the input does not show that it was
  complete.
- Requests are sent one at a time, and the results come in the same order. After an interruption, the last result shows
  how far the batch came.

## Secrets

There are two: the access token, and the cron token, which is an argument of `cron get`. Neither may appear on standard
error.

- Log lines and transport errors contain the route from the API description, such as `/v1/cron/{cliToken}`, and not
  the real URL. They also leave out content types, which a server can fill with anything.
- `redact.go` replaces both tokens in error answers and transport errors, in case a server or proxy sends the request
  back. It works on decoded text, because JSON can write the same token in several ways.
- `net/http` writes some messages to the standard logger and quotes the server there. `cmd/ff3/main.go` therefore
  silences that logger before anything else. The log of `ff3` uses `slog` and is not affected.
- Usage errors show an argument that begins with a dash only up to its first `=`, so `--token=...` in the wrong
  place does not print the token.

Three cases are not covered:

- A token typed as an argument in the wrong place is printed as it was typed.
- A successful answer is printed as received, also if a server puts the token into it.
- If the connection breaks in the middle of a token that is sent back, the first part of it can appear.

`ff3 --log-level debug` writes the operation, and for each request the method, the route, the status and the duration.

## Tests

[Checks and tests](development.md#checks-and-tests) explains how to run them. Each level proves something else:

| Tests | Prove |
| --- | --- |
| Unit, `internal/adapter/firefly` | Binding, body check, mapping of answers and redaction, against a fake transport |
| Unit, `internal/handler` | Names, order of checking and sending, output and error texts, against a fake port |
| Unit, `cmd/internal/compose` | The golden list; that every operation of the API is a command |
| Unit, `internal/adapter/firefly/client` | The effect of every overlay action; that the generated table contains no logic |
| Integration, `WireSuite` | The request of every operation, compared with the API description and the overlay |
| Integration, `ProcessSuite` | The program as a process: signals, pipes, exit codes, servers that fail or stall |
| End-to-end | The container image against a real Firefly III |

- `WireSuite` reads the API description and the overlay itself and shares no code with the generated client. It finds
  what the generator, the template or the adapter gets wrong.
- Two end-to-end tests, `spec-routes` and `spec-params`, compare routes and query parameters with the server, see
  [How spec and server are compared](firefly-iii-api.md#how-spec-and-server-are-compared).
- Generated files are excluded from lint and from the coverage. The unit tests above check their structure, and CI
  fails if `make generate` changes them.

## Deliberate limits

[Known limits](known-limits.md#what-does-not-work) lists what users notice. The reasons for a developer who wants to
change one of them:

- Lists are not paged automatically. A list command prints one answer of the server, and a script can loop until
  `meta.pagination.total_pages`.
- Failed requests are not repeated. After a transport error nobody knows whether a booking was made.
- There is no mode that accepts unknown fields or filters them. It would be a second way in, without the check;
  `--print-fields` with `jq` filters in front of `ff3`.
- There is no other output format. `jq` can shape the JSON.
- The header parameter `X-Trace-Id` of the API has no flag. Header parameters are not part of the generated table.
