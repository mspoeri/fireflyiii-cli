# ff3 CLI Architecture

> Version: 1.4.33
> Status: 1.4.0 approved in architecture review round 5; amendments 1.4.1 to 1.4.33 approved in amendment
> reviews; v0.1.0 contains 1.4.14
> Last Updated: 2026-12-25

Revision history:

- 1.4.33 makes a single run fail when a successful JSON answer does not parse (decided by the user): nothing on
  stdout, a fixed error text and exit code 1, instead of the broken body and exit code 0 (section 7 "Answers That
  Do Not Parse"). Batch mode, empty answers and answers of kind binary stay as they are.
- 1.4.32 renames the command from `firefly` to `ff3` (decided by the user): binary, `cmd/ff3`, release files,
  container image, help and error texts. The repository, the module path and the `FIREFLY_*` settings keep their
  names, as does everything that means the server, for example `internal/adapter/firefly` and the error prefix
  `firefly api:`. Older entries below keep the old name.
- 1.4.31 states the limits of hiding the tokens (review of 1.4.30): what the server sends and what the program
  logs, not a secret typed in the wrong place; the two echo cases apart; where the standard logger is silenced.
- 1.4.30 describes the two integration suites (section 12), records that a batch reports a JSON answer that does
  not parse while a single run prints it (section 7), and widens the secrets rule to transport errors that quote
  the server's answer (section 10).
- 1.4.29 extends the 1.4.28 rule to `invalid flag: bad flag syntax:`, which printed `---token=<token>` (code
  reviewer).
- 1.4.28 stops usage errors from printing flag values: an argument that starts with `-` is shown only up to its
  first `=` (found by the code reviewer; v0.1.0 prints `--token=<token>`). A `fix:` commit on
  `fix/strict-input-and-answers`.
- 1.4.27 simplifies the order hint: `--batch` gets the plain text always, like `--print-fields`; the hint names
  only why this argument is refused.
- 1.4.26 derives the order hint once completely, after the fourth correction: every kind of flag, both modes and
  every kind of operation, each checked by moving the flag in a built binary. `--batch` after an argument gets the
  hint only for an operation that supports batch and has no path arguments (found by the reviewer; the batch
  support part by the architect).
- 1.4.25: `--print-fields` after an argument gets the plain `unexpected argument` text instead of the order hint,
  because moving it only leads to `--print-fields takes no other flags or arguments` (found by the developer).
- 1.4.24 answers the review of 1.4.23:
  - the list of changed tests is complete, found with `git grep` for every old text on `feat/usage-hints`
    (`webhooks_test.go` and `cligroup_test.go` were missing);
  - in batch mode a query flag after the inputs gets the plain text;
  - a compose test keeps operation flags apart from the global flags;
  - the missing-unit rule is stated without reading error texts, checked against the code of 2f094c5.
- 1.4.23 corrects three usage hints of 1.4.16 that the code review of `feat/usage-hints` found misleading, and lists
  every hint text in one place (section 7 "Usage Hint Texts"):
  - help says `batch query key:` instead of `batch envelope key:`, since the name goes inside `query`;
  - "flags go before arguments" only for a flag of the operation; a global flag gets its own hint; anything else
    gets the plain text;
  - a duration without a unit reads `missing unit` from the flag, the environment and the config file alike, also
    for `1m30`;
  - a YAML alias for a duration stays without the hint (it is still refused).
- 1.4.22 answers the review of 1.4.21:
  - every field that `get` returns and an update body lacks was checked live, with an update of another field
    alone and with a full `get | keep | update`; only `prohibited` is lost (section 14 "Kept or Lost");
  - the `prohibited` overlay entry moves to the `fix/strict-input-and-answers` pull request, takes over the
    `RuleTriggerStore` definition, and the overlay unit test asserts it;
  - the rules recipe guards a missing `actions` and sends the actions exactly as returned, because a missing
    `value` gives a 500 and a `null` one does not; a trigger without a value needs no exemption (checked live);
  - the `category_name` example changes one split only;
  - trigger `order` numbers may change on a title-only update; the sequence stays (checked live).
- 1.4.21 records the technical writer's findings on the update recipes and a systematic comparison of the request
  bodies with what 6.7.23 reads:
  - a rule trigger lost its `prohibited` in `get | update` (overlay entry);
  - the rules recipe broke on actions without a value;
  - an ID wins over a new name;
  - the other differences go to section 14.

  All were checked live.
- 1.4.20 aligns the response mapping table and the output rules with the approved format rule (code reviewer).
- 1.4.19 records two findings of the code reviewer (code review round 2), who checked the behaviour: a query value
  of only whitespace is refused like an empty one, and an upload's first bytes are read before the request.
- 1.4.18 answers review round 2 of 1.4.15 to 1.4.17:
  - "this command" in the single-run format message;
  - `UnexpectedFormat` in the port listings;
  - operation counts with the overlay;
  - media types compared without parameters.
- 1.4.17 answers review round 1 of 1.4.15 and 1.4.16, and adds the technical writer's findings:
  - empty flag values are a value check;
  - duplicate keys are found by a syntactic token pass;
  - the format rule covers every operation, downloads and exports included (checked live);
  - `--print-fields` precisions;
  - a bare `0` duration;
  - pull request stacking;
  - transaction split warnings;
  - the moved documentation pages.
- 1.4.16 specifies the usability changes the user approved after v0.1.0, for pull requests of their own:
  - non-JSON answers fail;
  - hints for flags after arguments, for durations without a unit and for rejected uploads;
  - batch envelope keys in help;
  - `--print-fields` for read-modify-write pipes, proven live for accounts, transactions, rules and recurrences.

  It also records the developer's wordings of the review fixes, which are not in v0.1.0: empty query values,
  duplicates, interrupted batches, directories, timeout and url. It records the user's decision E8: duplicate
  keys inside a body are refused.
- 1.4.15 corrects three facts found while writing the user documentation:
  - `users update` keeps the role when the body has one;
  - the currency lists answer 500 only once objects exist;
  - the command is `rules validate-action-expression`.

  It also records the documentation step and the hand check of overlay actions on upgrades, and the contract
  consequences of code review round 1 (interrupted batches, envelope checks, timeout and url validation, directory
  uploads, required fixtures, non-UTF-8 batch output).
- 1.4.14 documents two details of the final step 4 code: the adapter decides the `check FIREFLY_TOKEN` hint before
  redaction and passes it as `ResponseError.Unauthenticated`; secrets are replaced longest first.
- 1.4.13 records the user's decision on E7 (no proxy support) and corrects 1.4.12 after its review round 1:
  - path-value wording;
  - errors of downloads and exports, which now come as JSON;
  - exact body keys;
  - the place of query flags with `--batch` in the reporting order;
  - redaction of parsed answers;
  - `--batch` given twice;
  - request-building errors.
- 1.4.12 records the findings of the last test batch and the deviations of the implemented step 4:
  - the user's decision on the upstream spec (section 17);
  - `Accept` puts JSON first for binary operations;
  - cron token secrecy;
  - repeated scalar flags are an error;
  - the 401 hint only for `Unauthenticated.`;
  - the generated code moves into `internal/adapter/firefly/client`;
  - a proxy setting is open (E7);
  - server facts.
- 1.4.11 answers amendment review round 3: `spec-params` covers enabled operations only, so its stale rule
  depends on the pending list; plus four precisions on the drift tests.
- 1.4.10 answers amendment review round 2:
  - the route comparison and parameter tests are e2e tests and move into step 2, with their own subtests;
  - an exact specification of both drift tests and the golden line format;
  - the reading phase gets its own step in the reporting order;
  - wildcards at the path and method level fail the overlay classifier.
- 1.4.9 answers amendment review round 1:
  - B1: the port gets `Validate`, so every request is checked before the first one is sent;
  - B2: the Overlay Reading Rule follows the real merge semantics of oapi-codegen v2.9.0. The complete overlay with
    every planned fix was generated and checked (section 14);
  - the parameter check becomes a repository e2e test;
  - string currency ids are checked on the update schemas;
  - smaller corrections.
- 1.4.8 closes the findings of test batch 6 (tags, chart, insight, summary), checked against 6.7.23 on PostgreSQL:
  - a mechanical check of every spec query parameter against what the server reads;
  - overlay fixes for parameter names, for a missing chart filter, for a dead enum value and for an id type;
  - the batch reason for missing required query values;
  - server facts.
- 1.4.7 closes one design defect and three contract points found by test batch 5 (webhooks, search,
  autocomplete), checked against 6.7.23 on PostgreSQL:
  - repeated query values of non-exploded parameters are joined, so `--types a --types b` filters by both;
  - list-of-enum flags get a `one of:` line and a check per element;
  - root-level map paths;
  - the `unused` overlay fix;
  - webhook and search drift.
- 1.4.6 closes contract gaps found while writing the batch-4 e2e tests (server facts checked by the test author
  against 6.7.23 on PostgreSQL):
  - the empty-input reason;
  - the path form for map values and array items;
  - body fields sorted in help;
  - the flag order of the pagination fixes;
  - the order in which usage errors are reported;
  - the recurrence rules;
  - more server facts;
  - a correction of the Overlay Reading Rule: deeper `$.paths` targets now modify existing operations instead of
    failing.
- 1.4.5 closes contract gaps found while writing the batch-3 e2e tests, each checked against 6.7.23 on PostgreSQL:
  - no local date-format check;
  - enum value order and query enum wording;
  - rejection line order;
  - the exact help layout of an operation;
  - explicit `null` in read-modify-write pipes;
  - `page` and `limit` overlay entries for 5 paginated lists;
  - four server facts.
- 1.4.4 closes drift and contract gaps found while writing the batch-2 e2e tests, each checked with curl against
  6.7.23 on PostgreSQL:
  - four new overlay fixes;
  - enum values checked in bodies;
  - the `Accept` rule stated for binary operations;
  - error lines without a server message;
  - usage wordings for `--batch`, a second upload input and flags after arguments;
  - the reason text for wrong JSON types.
- 1.4.3 fixes three stale spots: the unknown-verb wording, the PostgreSQL start-up time, and the name of
  `E2E_POSTGRES_IMAGE`.
- 1.4.2 closes contract gaps found while writing the e2e tests (checked with curl against 6.7.23 on PostgreSQL):
  - the e2e harness uses PostgreSQL instead of SQLite (user decision);
  - a `Content-Type` header on every POST and PUT;
  - the server's 204 for `notifications test`, its 200 for `currencies set-primary`, and its 500 for
    `currencies list-exchange-rates`;
  - one stderr format for all usage-class errors, with exact wordings;
  - batch `invalid` text without the input prefix;
  - no local enum check on path arguments.
- 1.4.1 closes the five documentation gaps of the round-5 approval: the body deadline and context lifetime,
  unit cases for streaming, oversized successful bodies, deeper `$.paths` targets, and a wrong "below".
- 1.4.0 answers review round 4 (R4-1 to R4-9).
  - One overlay reading rule for the route and completeness tests.
  - Transport errors get their own stderr prefix.
  - Binary results are streamed through the port.
  - Batch lines carry `kind` for `ok` too, and the `error` text is specified.
- 1.3.0 records the user's final decisions and answers review round 3 (R3-1 to R3-9). No escalation is open.
  - Batch mode checks strictly per line.
  - The port carries a domain outcome instead of HTTP status and content type (E3 point 4 rejected, redesigned).
  - E3 points 1 to 3 and E4 a are approved.
  - The six suspicious request schemas were checked against a live 6.7.23 instance; one overlay fix is needed.
  - The naming rules are written out exactly, and flag names are in the golden file.
  - The e2e contract gains suite naming, object-creation rules and exchange-rate isolation.
- 1.2.0 recorded the naming, strict-body and server-route decisions (review round 2).
- 1.1.0 answered review round 1.
- 1.0.0 was the first draft.

`ff3` is a command-line client for the complete Firefly III API v1. It is built on the go-template and keeps its
layers, its configuration mechanism, its lint configuration and its I/O conventions. This document describes the end
state after the template adoption: module `github.com/mspoeri/fireflyiii-cli`, binary `ff3` in `cmd/ff3`,
environment prefix `FIREFLY_`, no server binary.

## 1. Requirements Summary

### Must Have

- R1: every operation the server 6.7.23 serves is a command. That is the 244 operations of the vendored spec plus
  the 4 server-only routes added through the overlay (section 14), 248 commands in 37 groups.
- R2: command shape `ff3 <group> <verb> [params] [input...]`; names by the rules of section 7.
- R3: typed client generated with oapi-codegen from the vendored spec.
- R4: request bodies are JSON from stdin or file arguments (`cat` convention), checked strictly against the
  generated request type before sending: known fields are type-checked and unknown fields are rejected.
  - A single run with a failing input exits 2 and sends nothing.
  - In batch mode, the check applies per line: a failing line is not sent and is reported `invalid`, the other
    lines are sent, and the process exits 1 (section 7).
  - Attachment upload sends raw bytes.
- R5: `--batch` reads NDJSON, one request per line, one JSON result line per request on stdout; streaming, no batch
  size limit.
- R6: stdout carries results only; logs and diagnostics go to stderr; exit codes 0, 1, 2 via `internal/apperror`
  (template behaviour).
- R7: settings `url`, `token`, `timeout` (default 30s) through the template configuration mechanism.
- R8: e2e tests against `fireflyiii/core:version-6.7.23`, reproducible in CI. Commit order, decided by the user:
  harness, then all e2e test commits (one per group, failing), then the generated client, then the CLI plumbing,
  then one `feat` commit per group (section 13).
- R9: one pull request for the whole feature set.

### Constraints

- C1: `.golangci.yaml` unchanged apart from the approved module path and main path adoption edits; no `nolint`.
- C2: the template's layer rules (depguard) and principles are binding. The approved deviations are listed in
  section 17.
- C3: main `go.mod` holds the standard library, `go.yaml.in/yaml/v3`, `testify` and `oapi-codegen/runtime` v1.10.0.
  The runtime module is approved by the user's choice of a typed oapi-codegen client. It brings the indirect modules
  `github.com/google/uuid`, `github.com/apapsch/go-jsonmerge/v2` and `github.com/oapi-codegen/nullable`. AGENTS.md
  "Decisions" lists the standard library, `go.yaml.in/yaml/v3` and `testify`; the generated-client commit adds
  `oapi-codegen/runtime` there (section 13).
- C4: contract is the Firefly III OpenAPI spec v6.7.8 (newest published) plus our overlay; the test server is 6.7.23.
- C5: authentication with a Bearer personal access token.
- C6: no HTTP vocabulary crosses the port: no status number, no content-type string, no `Location` (user decision,
  section 17).

### Non-Requirements

Automatic pagination, retries, concurrency in batch mode, output formatting (tables, YAML), OAuth flows, interactive
prompts, shell completion, the HTTP server of the template.

### Unknowns

- U1: field-level differences between spec 6.7.8 and server 6.7.23 beyond the ones checked (section 14). Because
  bodies are checked strictly, a field the server needs but the spec lacks is rejected by the CLI until an overlay
  entry adds it; e2e tests and users find these.

## 2. System Context

```mermaid
graph LR
    User[User or shell pipeline] -->|args, stdin, files| CLI[ff3]
    CLI -->|stdout: response JSON or bytes| User
    CLI -->|stderr: logs, errors| User
    CLI -->|HTTPS, Bearer token| FF[Firefly III API v1]
    Env[FIREFLY_* env, YAML config file] --> CLI
```

| Interface | Description | Technology |
| --- | --- | --- |
| Command line | `ff3 [global flags] <group> <verb> [flags] [args]` | `flag`, in `cmd` only |
| stdin, files | one JSON document per input, NDJSON in batch mode, bytes for upload | `cli.ForEachInput` |
| stdout | response body as received, batch result lines | injected `io.Writer` |
| stderr | slog output and the final `error: ...` line of the main | `log/slog` |
| Firefly III | `<url>/api/v1/...` with Bearer token and an `Accept` header per operation | generated client |

## 3. Package Layout

```text
api/firefly-iii/
  v1.yaml                        vendored spec v6.7.8, byte-identical to upstream
  overlay.yaml                   our additions and fixes (section 14)
  client.yaml                    oapi-codegen config: models and client -> api.gen.go
  operations.yaml                oapi-codegen config: binding table -> operations.gen.go; pending list
  operations.tmpl                user template that renders the binding table
  no-client-with-responses.tmpl  one-line override that drops the unused ClientWithResponses
cmd/ff3/main.go                  silences the standard logger, reads the process, calls compose.RunCLI, maps
                                 the error to the exit code
cmd/internal/compose/            factories and RunCLI; testdata/commands.golden
cmd/internal/compose/config/     settings; LoadOperation for the flag-only operation parameters
cmd/internal/exitcode/           unchanged
internal/apperror/               unchanged
internal/cli/                    dispatcher, IO, version; changed: help for verbs; new: operation.go
internal/port/firefly.go         FireflyAPI, request, result, operation descriptor, domain errors
internal/adapter/firefly/        binding.go, body.go, outcome.go, meta.go, api.go (hand-written)
internal/adapter/firefly/client/ generate.go, api.gen.go, operations.gen.go, generated_test.go, overlay_test.go
internal/domain/firefly.go       Firefly service (pass-through)
internal/handler/                firefly_names.go, firefly_cli.go, firefly_single.go, firefly_batch.go,
                                 firefly_errors.go
test/e2e/                        harness (firefly.sh, personal-access.php, routes.php, firefly_test.go),
                                 one suite file per group
```

Changes to the template's `internal/cli`:

- `Dispatcher.runHelp` accepts `help <command>` and `help <group> <verb>`; today it allows one name only.
- `cli.Usage` becomes `func(w io.Writer, command, verb string)`; `verb` is empty except for operation help.
- New `operation.go` with data types only (section 6).
- A group command's `Run(ctx, args)` receives the raw arguments after the group name, as every command does today.
  It ignores them apart from the verb and uses the `cli.Invocation` it got through its constructor, which `config`
  parsed from the same arguments.

```mermaid
graph TD
    main[cmd/ff3 main] --> compose[cmd/internal/compose]
    main --> exitcode[cmd/internal/exitcode]
    compose --> config[compose/config]
    compose --> handler[internal/handler]
    compose --> domain[internal/domain]
    compose --> adapter[internal/adapter/firefly]
    compose --> cli[internal/cli]
    config --> cli
    config --> apperror[internal/apperror]
    handler --> domain
    handler --> port[internal/port]
    handler --> cli
    handler --> apperror
    domain --> port
    adapter --> port
    adapter --> runtime[oapi-codegen/runtime]
    cli --> apperror
```

Every arrow is an import. No arrow points into `handler` from `cli`, `domain` or `adapter`, and the only arrow
leaving `domain` goes to `port`. There is no import cycle: `config` imports `cli` and `apperror`, neither imports
`config` or `handler`.

### Dependency Directions Mapped to depguard

| Package | Imports | depguard rules that apply |
| --- | --- | --- |
| `internal/domain` | stdlib, `internal/port` | `domain-allow`, `domain`, `central-config`, `central-config-yaml` |
| `internal/port` | stdlib (`context`, `errors`, `io`) | `port`, `central-config`, `central-config-yaml` |
| `internal/adapter/firefly` | stdlib, `internal/port`, `oapi-codegen/runtime` | `adapter`, `central-config` |
| `internal/handler` | `domain`, `port`, `cli`, `apperror` | `handler`, `central-config`, `central-config-yaml` |
| `internal/cli` | stdlib, `internal/apperror` | `infrastructure`, `central-config`, `central-config-yaml` |
| `cmd/internal/compose/config` | `flag`, YAML, `internal/cli`, `internal/apperror` | none; `flag` is used here only |
| `cmd/internal/compose` | everything it wires | none; the compiler limits importers to `cmd/` |

- `domain-allow` is strict: `$gostd` and `.../internal/port` only. `domain` denies `net/http`, adapter, handler, cli,
  apperror and logging, also in tests.
- The port uses `map[string][]string` for query values, not `net/url`, and has no HTTP terms (C6).

The generated models never reach the domain: they live in the adapter package next to the client, and the port uses
only hand-written, generic types. Whether `domain-allow` admits `oapi-codegen/runtime` types such as
`openapi_types.Date` therefore does not arise. The type mapping (section 5) removes `openapi_types` from the models.

### Generated Code Boundary (E4, Accepted)

`linters.exclusions.generated: strict` exempts `*.gen.go` from every linter, and the Makefile removes `*.gen.go`
from the coverage profile. The user accepted this for `operations.gen.go` under these rules:

- Package (1.4.12, as implemented): the generated files live in their own package `internal/adapter/firefly/client`,
  with `generate.go` and the tests of the generated code (`generated_test.go`, `overlay_test.go`). The hand-written
  adapter `internal/adapter/firefly` imports it.
  - Reason: `cyclop` checks the package average (`package-average: 5`), which was 6.76 with generated and
    hand-written code in one package. `.golangci.yaml` is unchanged.
  - Fit: the new package is under `internal/adapter/**`, so the `adapter` depguard rule covers it, and it imports no
    `internal` package. The edge from the adapter to its own generated client stays inside the adapter.
  - Consequence: the binding table is exported, `client.Bindings()` with the types `client.Binding`,
    `client.OperationMeta`, `client.ArgMeta` and `client.QueryMeta`. The adapter wraps the descriptor in its own
    `operationMeta` (`meta.go`).
- `api.gen.go` is plain oapi-codegen output (models and client), like the template's former `api.gen.go`.
- `operations.gen.go` comes from our template. It may contain only declarations and one typed call per operation:
  no `if`, `for`, `switch`, `select`, `go`, `defer`, no error handling, no string building, no literal other than the
  operation's descriptor data. Prototype (245 entries): 0 control-flow statements, about 16 lines per operation.
  Its descriptor type is adapter-internal (`operationMeta`), so the generated file imports no `internal` package.
- Everything that decides something is hand-written and linted, and its unit tests count towards coverage:
  - `binding.go`: path and query binding by reflection over the typed values;
  - `body.go`: the strict body check;
  - `outcome.go`: HTTP status and content type to domain result and error;
  - `api.go`: transport, headers, error wrapping, `operationMeta` to `port.FireflyOperation`;
  - `handler/firefly_names.go`: the naming rules and overrides.
- `generated_test.go` (unit) parses both `*.gen.go` files with `go/parser`.
  - It fails on an import outside the allow list: `bytes`, `context`, `encoding/json`, `errors`, `fmt`, `io`,
    `net/http`, `net/url`, `strings`, `time`, `github.com/oapi-codegen/runtime`.
  - For `operations.gen.go`, it also fails on any statement other than declarations, assignments and the single
    `return` of each `call` function.

## 4. Template Principles and How They Are Kept

- Settings are resolved only in `cmd/internal/compose/config`, and only the main reads the environment: `url`,
  `token` and `timeout` are ordinary settings; operation parameters are parsed there too (section 6).
- `flag` is forbidden in `internal/*` and no flag parser is rebuilt there: all flag parsing uses `flag.FlagSet` in
  `config`; `internal/cli` gets plain data types only.
- Compose factories return concrete types (`ireturn`): `FireflyAdapter` returns `*firefly.API`, `FireflyDomain`
  returns `*domain.Firefly`, `FireflyCommands` returns `[]cli.Command`.
- Driving adapters live in `internal/handler`; adapters implement ports and import neither domain nor handler;
  the domain imports the standard library and `port` only.
- Ports are defined by the domain's needs: the port speaks in results and domain errors (section 8), not in HTTP
  terms.
- Checking before sending (1.4.9): the port has `Validate` next to `Call`, so the handler checks every request
  through the domain before it sends the first one (section 10). Validation stays in the adapter, where the typed
  values are.
- Handlers call the domain: the command catalogue comes from `domain.Firefly.Operations()`, which delegates to the
  port. Handlers receive plain structs (`cli.Invocation`), never flags or env.
- `RunCLI` builds every adapter and domain service eagerly. The adapter's constructor cannot fail, so `version` and
  `help` work without `FIREFLY_URL`.
- Errors are sentinels or wrapped with `%w`; external errors are wrapped in the adapter; the handler adds the
  `apperror` class.

Approved deviations (section 17): flag-only operation parameters, flag names derived in the handler, a second
configuration call after the services exist, and the generated table outside lint and coverage.

## 5. Code Generation

Two oapi-codegen runs read `api/firefly-iii/v1.yaml` with `overlay.yaml` applied.
`internal/adapter/firefly/client/generate.go` drives them (build tag `generate`, the pattern of the template's former
`internal/handler/api/generate.go`). `make generate` runs them, the output is committed, and CI fails if
regenerating changes anything (existing check).

| Output | Config | Content | Size, measured |
| --- | --- | --- | --- |
| `api.gen.go` | `client.yaml` | models, `Params` structs, `Client` with one method per operation | 37,200 lines |
| `operations.gen.go` | `operations.yaml` | one binding constructor per enabled operation | 16 lines each |

Options:

- `output-options.type-mapping` (both): the `string` formats `date`, `date-time`, `uuid`, `email`, `binary` and
  `json` map to `string`.
  - Strict date parsing would reject `"date": "2026-01-01"` in transaction bodies (`format: date-time`), which
    Firefly accepts; the server validates formats. The same holds for `BillStore.date` and `BudgetLimitUpdate`
    `start`/`end` (`format: date-time`), where 6.7.23 accepts a plain `2028-01-05` (checked by the test author).
  - Consequence: the strict check never validates date, date-time, UUID or e-mail formats locally. It checks only
    that such a field is a JSON string.
  - `json` is used once, by the `query` parameter of `bulkUpdateTransactions`. Mapped to `string`, it takes the
    JSON text as given (verified: the field becomes `Query string`).
- `output-options.user-templates` (both): `client-with-responses.tmpl` is replaced by a template containing one Go
  comment; the response-parsing client (27,000 lines) is not used. A body of only `{{/* */}}` does not replace the
  built-in template (text/template keeps the existing definition), so the override contains real text.
- `output-options.overlay.path` (both): `api/firefly-iii/overlay.yaml`.
- `operations.yaml` only: `client.tmpl` replaced by `operations.tmpl`; `exclude-operation-ids` as the pending list
  (section 13).

Verified with oapi-codegen v2.9.0 (the version in `tools/go.mod`) in a scratch module, all outputs written outside
the repository:

- Both files generate for all 244 operations without changes to the vendored spec. They pass `go build` and `go vet`
  together, including:
  - integer path parameters (8) and `$ref` path parameters (`configuration`);
  - array query parameters (`accounts[]`, 38 of type `[]int64`);
  - the `vnd.api+json` body of `updateCurrency` and the octet-stream upload;
  - the 46 JSON bodies.
- `output-options.overlay` works: an overlay action that adds `GET /v1/notifications/test/{channel}` produces a 245th
  client method and table entry, and the result compiles.
- Operations without a parameter object need the template's `RequiresParamObject` branch; the prototype handles it.
- The template emits each operation's 2xx content types: 143 `application/vnd.api+json`, 56 `application/json`,
  11 `application/octet-stream` (download, exports), 1 `application/json` plus `x-www-form-urlencoded`
  (`getConfiguration`), and 34 operations whose 2xx response has no body. They stay in the adapter: `api.go` uses
  them for `Accept` and maps them to result kinds for the port descriptor.
- Query binding by reflection, prototyped against the generated types with `runtime.BindQueryParameter`:

| Case | Result |
| --- | --- |
| `accounts[]=1&accounts[]=2` into `*[]int64` (explode) | `[1 2]` |
| `*bool` `active=false`, `*int32` `page=2` | bound |
| `page=abc` | error from `strconv.ParseInt` |
| required `end` missing | `query parameter 'end' is required` (runtime text; `binding.go` checks first, below) |
| unknown key `bogus` | our error (no `form` tag matches) |
| `$ref` enum `objects=budgets` (`DataDestroyObject`) | bound |
| `objects=nonsense` | bound by the runtime; rejected by our `Valid()` check (below) |
| `bulkUpdateTransactions` `query` with JSON text | bound as `string` |
| tag with `,omitempty` suffix | name taken before the comma |

The runtime does not check enum values. The generated enum types have a `Valid() bool` method (verified for
`DataDestroyObject`), so `binding.go` rejects a query value whose field type has `Valid()` and reports false.

Path arguments are not checked against enums (1.4.2). A path argument names an object on the server, and the server
serves names the spec's enum lacks: `configuration get-single configuration.enable_exchange_rates` answers 200 on
6.7.23, although `ConfigValueFilter` does not list it. Checking locally would block valid requests, and the server
already answers an unknown name with kind `not-found`. So `binding.go` binds path values into their typed variables
without calling `Valid()`. Query enums stay checked; if one turns out to be stale, an overlay entry extends it.

Rejected layout: models in `internal/port/fireflyapi` and the client in the adapter. oapi-codegen cannot map
references inside one document to another package (`import-mapping` takes only external `$ref` files); a dot import
of the models package compiles (verified) but puts 10,000 lines of external-API types into the port.

### The Binding Table

`operations.tmpl` renders one constructor per operation (prototype output, abbreviated):

```go
"getBudgetLimit": func() binding {
    var id string
    var limitId int
    var params GetBudgetLimitParams
    return binding{
        meta: operationMeta{ID: "getBudgetLimit", Method: "GET",
            Path: "/v1/budgets/{id}/limits/{limitId}", Summary: "Get single budget limit.",
            PathParams: []string{"id", "limitId"}, Query: []queryMeta{}, Body: "",
            Responses: []string{"application/vnd.api+json"}},
        path:   []any{&id, &limitId},
        params: &params,
        call: func(ctx context.Context, c *Client, contentType string, body io.Reader) (*http.Response, error) {
            return c.GetBudgetLimit(ctx, id, limitId, &params)
        },
    }
},
```

Operations with a JSON body also set `body: new(<BodyType>)`; operations with a body call `c.<Operation>WithBody`.

The hand-written adapter code does the same for every operation:

1. Path (`binding.go`): `runtime.BindStyledParameterWithOptions("simple", name, value, path[i], ...)` per path value.
   An empty value, `.` and `..` are rejected before binding, because they would address another resource
   (`budgets/3/limits/..` is the budget itself). The message names the command and the argument, like every
   other path value error (section 7): `error: usage error: budgets get-limit: <limitId>: invalid value ".."`, and in
   a batch line `path limitId: invalid value ".."` (corrected in 1.4.13).
2. Query (`binding.go`): walks the `Params` struct by reflection. For each field with a `form` tag (the name is the
   part before the comma), it binds each value with `runtime.BindStringToObject` into the field's element type,
   then runs the `Valid()` check for enums (1.4.12, as implemented: `BindQueryParameter` is deprecated and fails
   lint). Values are bound one by one, so an error names the value. `explode` is the parameter's own setting from
   the spec, which the template emits into the descriptor; the generated client serializes with the same setting.
   For a list of enums, `Valid()` runs on every element. A query key without a field is an error. Header fields
   (`X-Trace-Id`) have no `form` tag and stay unset.
   - Repeated values (1.4.7, design defect fixed): for a parameter with `explode: false`, `binding.go` joins the
     values of a repeated flag with `,` before binding, and the runtime splits them again. So
     `--types asset --types expense` and `--types asset,expense` give the same list, each element is
     enum-checked, and the client sends `types=asset,expense`. The fix is in the hand-written binding, not in the
     overlay: the spec already declares the right encoding, and only our binding ignored it.
   - Exploded parameters are bound as given: one value per flag occurrence.
   - Array query parameters of the spec and the encoding the server needs (checked live, 1.4.7):

     | Parameter | Operations | Spec encoding | Server needs |
     | --- | --- | --- | --- |
     | `accounts[]` | 29 (chart, insight, ...) | form, explode | `accounts[]=1&accounts[]=2` |
     | `bills[]`, `budgets[]` | 1 each (insight) | form, explode | as `accounts[]` |
     | `categories[]`, `tags[]` | 3 each (insight) | form, explode | as `accounts[]` |
     | `types` | `autocomplete get-accounts` | form, no explode | `types=asset,expense` |
     | `unused` | `data destroy` | form, explode, int64 array | `unused=true` (overlay fix) |

     - `accounts[]=1,2` gives only account `1`; `types=asset&types=expense` keeps only the last value.
     - Checked live: the five bracket parameters `accounts[]`, `bills[]`, `budgets[]`, `categories[]` and `tags[]`
       work as `x[]=1&x[]=2` (`accounts[]` by the architect, the other four by the test author in 1.4.8). Without
       the brackets, insight ignores the filter silently. `types` and `unused` were checked live by the architect
       as described in the table.
     - `chart get-account-overview` gains `accounts[]` by overlay (section 14, 1.4.8).
     - With the bracket names, `--accounts 1,2` fails locally: `--accounts: invalid value "1,2", expected
       integer`.
     - `unused` is a boolean on the server (`DestroyController` reads `$request->boolean('unused')`; `unused=1`
       gives 422 `The selected unused is invalid.`, `unused=true` gives 204). An overlay entry turns its schema
       into an optional `boolean`, so the flag becomes `--unused` without a value. It is in the generated-client
       commit. Generated with the overlay: `Unused *bool` (section 14, proof).
3. Body (`body.go`), strict:
   - The input must be exactly one JSON value; it is decoded into `map[string]json.RawMessage` level by level and
     compared with the `json` tags of the generated type, recursively through nested structs, slices and maps.
     Keys match exactly, case included (1.4.13): `Name` is an unknown field where the type has `name`, although
     `json.Unmarshal` alone would accept it case-insensitively.
   - Duplicate keys (E8, decided in 1.4.16): a key that occurs twice in one object, at any level of the body, is
     refused. All duplicate keys are collected with their paths, sorted, and reported in one error, before any
     other finding.
     - How (1.4.17): a separate syntactic pass over the whole input, independent of the body type. It walks the
       tokens of a `json.Decoder` (`Token`, with `UseNumber`), keeps a set of the keys of every open object and
       builds each path in the form of the reasons below. So it also finds duplicates inside values that the type
       walk does not enter: `oneOf` unions (`PolymorphicProperty`), `any` and `map[string]any`. It runs first;
       when it finds a duplicate, no other check runs.
     - Keys compare exactly, case included: `Name` and `name` are two different keys and no duplicate. A doubled
       unknown key reports the duplicate (`duplicate fields: nmae`), not the unknown field.
   - Every unknown field is collected with its path (`created_at`, `transactions[0].foo`), sorted, and reported in
     one error. `DisallowUnknownFields` would stop at the first one.
   - Then a typed `json.Unmarshal` into the generated type checks the known fields' JSON types. Type errors are only
     checked once no unknown field was found; the first one is reported (`json.Unmarshal` returns the first).
   - Then every enum-typed field of the decoded value (found by reflection, nested included) must report `Valid()`;
     an invalid value fails like an unknown field (1.4.4).
   - Reason texts (1.4.4), used after `invalid request:` and in batch lines:
     - duplicate keys: `duplicate fields: <path>, <path>, ...`, sorted, the same form for one or several, for
       example `duplicate fields: name` or `duplicate fields: name, transactions[0].amount`; a duplicate date in a
       body that is itself a map gives `duplicate fields: 2026-04-01`;
     - unknown fields: `unknown fields: <path>, <path>, ...`, sorted;
     - wrong JSON type: `<path>: expected <type>, got <type>`, with the JSON type names `string`, `number`,
       `boolean`, `object`, `array` and `null`; for example `active: expected boolean, got string` or
       `transactions[0].amount: expected string, got number`;
     - path form (1.4.6): fields joined with `.`, array items as `[<index>]`, and map values as `.<key>` with the
       bare key, for example `rates.2026-04-01: expected string, got number`. `encoding/json` reports the path as
       `transactions.0.amount` and `rates.2026-04-01` (checked with Go 1.27). `body.go` converts it by walking the
       Go type along the path: a segment below a slice becomes `[n]`, a segment below a map stays `.key`. Unknown-
       field paths use the same form. A value of a body that is itself a map (`exchange-rates store-by-pair`, a
       date-to-rate map) has no parent, so its path is the bare key without a leading dot:
       `2026-04-01: expected string, got number` (1.4.7);
     - invalid enum value in a body: `<path>: invalid value "<value>"`, without a value list. The generated code
       has `Valid()` but no list of values, and the template can reach only parameters, not body schemas (checked
       in 1.4.5). Listing body values would need an override of `constants.tmpl` that adds generated code to
       `api.gen.go`, which goes beyond the accepted E4 scope and is therefore not planned;
     - more than one JSON value: `more than one JSON value`;
     - a number that does not fit an integer field (a fraction or an overflow): `<path>: expected integer, got number
       1.5` (1.4.12, as implemented; the body check walks the JSON itself instead of converting `json.Unmarshal`
       errors, and a top-level `null` is a wrong type);
     - no JSON value at all (an empty input, or only whitespace): `no JSON value` (1.4.6);
     - not JSON: `invalid JSON: <decoder error>`.
   - `required` lists of the spec are not enforced; the server enforces them. Several are stale in spec 6.7.8
     (section 14), so enforcing them would reject valid requests.
   - Fields of `oneOf` types (`json.RawMessage` unions in the generated models) are type-checked by their generated
     `UnmarshalJSON` only; unknown-field detection stops there.
   - The original bytes are then passed to `call`, so explicit `null` values reach the server; re-encoding the typed
     struct with `omitempty` would drop them.
4. Response (`outcome.go`): maps the HTTP response to a `port.FireflyResult` or a domain error (section 8).
5. Every local failure is wrapped with `port.ErrInvalidRequest`.

The descriptor also gets the top-level body field names (from the `json` tags, filled at run time by `body.go`,
sorted by name in byte order, because oapi-codegen emits struct fields sorted and not in spec order), so
`ff3 help <group> <verb>` lists the fields an update accepts. Read-modify-write pipes need that list to strip a
`get` response down to the update schema.

## 6. Per-Invocation Parameters: The Key Decision

Problem: 248 operations take path ids and query parameters (`page`, `limit`, `start`, `end`, `type`, `accounts[]`,
...). `flag` may be used only under `cmd/`, handlers must receive plain structs, and no flag parser may be rebuilt in
`internal/*`.

| Option | Summary | Principle bent | Verdict |
| --- | --- | --- | --- |
| a | `config` parses the selected operation's flags | config's "every setting has env and YAML" | **approved** |
| a' | every parameter becomes a full setting | none formally | rejected |
| b | positional ids, query only in a JSON envelope on stdin | none | rejected |
| b' | `name=value` arguments parsed in the handler | "no flag parser in `internal/*`" | rejected |
| c | compose injects a `flag`-based parse function into handlers | "handlers never read flags" | rejected |

- a': about 1,100 names like `FIREFLY_ACCOUNTS_LIST_PAGE`; a forgotten exported variable would silently change
  requests.
- b: `ff3 transactions list --start ...` becomes impossible and every filtered GET needs a pipe. It contradicts
  `[params]` in the decided command shape. Batch mode uses this envelope.
- b': a hand-written parser of named arguments in `internal/*`, which the constraint forbids in substance.
- c: the handler triggers flag parsing at run time, which bends more than a.

### How Option a Works: Two-Phase Loading

```mermaid
sequenceDiagram
    participant R as compose.RunCLI
    participant C as config
    participant A as adapter
    participant S as domain.Firefly
    participant H as handler
    participant D as cli.Dispatcher
    R->>C: LoadCLI(args, sources)
    C-->>R: CLIConfig (logging, Firefly settings, Command, raw Args)
    R->>A: FireflyAdapter(cfg.Firefly)
    R->>S: FireflyDomain(api)
    R->>H: FireflySpecs(svc.Operations())
    R->>C: LoadOperation(cfg.Command, cfg.Args, specs)
    C-->>R: cli.Invocation, or help request, or usage error
    R->>H: NewFireflyCommands(streams, logger, svc, specs, invocation)
    R->>D: Run(cfg.Command, cfg.Args)
```

- `LoadCLI` keeps its signature. A group command has no settings, so `LoadCLI` hands it its raw arguments, like
  any command without settings today; `<group> -h` already becomes `help <group>` there.
- The logger exists before the specs are built. `FireflySpecs` is a pure function that cannot fail; unique names
  are guaranteed by the golden-list test (section 12).
- `LoadOperation(command, args, specs)` returns `(cli.Invocation, error)`. It does nothing for commands that are not
  groups. Otherwise:
  - `args[0]` is the verb; a missing or unknown verb is `apperror.ErrUsage`, worded as in "Usage-Class Errors on
    stderr" (section 7), without a verb list; `ff3 help <group>` lists the verbs.
  - `-h`/`--help` after the verb returns an error wrapping `flag.ErrHelp`; compose then runs `help <group> <verb>`.
  - The flag set is built from the spec: `flag.Func` per string parameter (last value wins), an appending
    `flag.Func` per list parameter, `flag.BoolFunc` per bool parameter, and `--batch`. Values go into a
    `map[string][]string` under the API parameter name (`accounts[]`).
  - Without `--batch`, the first `len(spec.Args)` positional arguments are path values (too few is a usage error)
    and the rest are inputs. With `--batch`, any path argument or query flag is a usage error and all positional
    arguments are inputs.
- No environment variable or config file key is consulted for parameters. They never pass through `Register*`,
  `Set` or `File`, so `settings_test.go` keeps its universe and stays complete; `operation_test.go` in `config`
  covers parameter parsing.
- `CLIConfig` carries no per-request data; the `cli.Invocation` is a separate value.
- `internal/cli/operation.go` holds data only, no `flag`:
  - `ParamSpec{Flag, Name, Usage, Kind, Required}` with the kinds string, bool and list;
  - `OperationSpec{Group, Verb, OperationID, Summary, Args, Params, Body, BodyFields, Results}`, with the body kinds
    none, JSON and binary and the result kinds JSON, binary and empty;
  - `Invocation{Group, Verb, Args, Query map[string][]string, Inputs, Batch}`.
- Help: `config.CLIUsage(specs)` returns the `cli.Usage` function. It lists the verbs of a group, and the flags,
  path arguments and body fields of a verb, in the exact layout of section 7 "Operation Help".
- Required query parameters: `LoadOperation` fails when a flag marked required in the spec is missing (wording in
  section 7). Their values are checked by the adapter.
- Typing: `config` checks syntax only. `binding.go` binds each value into the typed `Params` field (section 5).
  These failures are `port.ErrInvalidRequest`, exit code 2, and nothing is sent.

## 7. CLI Contract (for the e2e Test Authors)

### Naming (Decided)

The user decided: names are derived mechanically from the `operationId`, "with a little understanding". Rules,
applied in this order by `handler/firefly_names.go` (R3-2: written out exactly as the reference script
implements them):

1. Group: the operation's resource, which is the first path segment after `/v1/`. `/v1/exchange-rates/{from}/{to}`
   is in `exchange-rates`.
2. Words: the `operationId` is split into lower-case words at lower-to-upper boundaries. A run of two or more
   capitals is one word (`getAccountsAC` gives `get accounts ac`).
3. Singular of a word, first matching case wins:
   - ends in `ies`: replace with `y` (`currencies` gives `currency`);
   - ends in `ches`, `shes` or `xes`: drop the final `es`;
   - ends in `ss`: unchanged;
   - ends in `s`: drop the `s` (`accounts` gives `account`);
   - otherwise unchanged.
4. Plural of a word, first matching case wins:
   - ends in `y`: replace with `ies`;
   - ends in `s`: unchanged;
   - otherwise append `s` (`batch` gives `batchs`; no operation ID contains such a form, so the output is
     unaffected).
5. Group noun forms: every word of the group segment singularised (singular form), and the same with the last word
   pluralised (plural form). `piggy-banks` gives `piggy bank` and `piggy banks`.
6. Group noun aliases, for forms the operation IDs use (data in `firefly_names.go`):

   | Group | Alias forms |
   | --- | --- |
   | `autocomplete` | `ac` |
   | `exchange-rates` | `currency exchange rate`, `currency exchange rates` |
   | `transaction-journals` | `journal` |
   | `rule-groups` | `group` |

7. Scan the words from left to right. At each position, try the group noun forms longest first:
   - a match directly after `without` is kept (`listTransactionWithoutBudget` gives
     `list-transaction-without-budget`);
   - any other match is dropped, together with a `by` directly in front of it (`listTransactionByAccount` gives
     `list-transaction`, `triggerRecurrenceRecurrence` gives `trigger`, `insightExpenseAsset` gives
     `expense-asset`).
8. If nothing would remain, the words stay as they are (does not occur today). The words are joined with `-`.
9. Overrides: for the operations below, the verb is set by hand instead.

| Operation ID | Rule result | Override | Reason |
| --- | --- | --- | --- |
| `listSpecificCurrencyExchangeRate` | `list-specific` | `get` | single rate by id; collision |
| `deleteSpecificCurrencyExchangeRate` | `delete-specific` | `delete` | collision with the pair variant |
| `listSpecificCurrencyExchangeRates` | `list-specific` | `list-pair` | rates of `{from}/{to}`; collision |
| `deleteSpecificCurrencyExchangeRates` | `delete-specific` | `delete-pair` | collision |
| `listSpecificCurrencyExchangeRateOnDate` | `list-specific-on-date` | `get-on-date` | one rate, like `get` |
| `deleteSpecificCurrencyExchangeRateOnDate` | `delete-specific-on-date` | `delete-on-date` | like `delete-pair` |
| `updateCurrencyExchangeRateByDate` | `update-by-date` | `update-on-date` | same path as `get-on-date` |
| `listTransactionByBudgetLimit` | `list-transaction-limit` | `list-limit-transaction` | path `limits/{id}/...` |
| `insightTransfers` | `transfers` | `transfer-asset` | path `transfer/asset`, like `expense-asset` |
| `primaryCurrency` | `primary` | `set-primary` | POST sets it; `get-primary` reads it |

Result, checked over all 248 operations, and reproduced independently by the reviewer from this text: 0
collisions, 10 overrides. Without the overrides there would be 2 collisions (the `list-specific` and
`delete-specific` pairs).

Upstream inconsistencies that the rules keep, deliberately (none collides or is ambiguous; an override is the fix
if wanted later): `autocomplete get-tag` (singular) next to `get-accounts`; `transaction-journals list-links` and
`currencies list-exchange-rates` (plural) next to `list-<singular>`; `configuration get-single <name>`;
`webhooks get-messages` and `get-single-message`; `currencies get-default` (deprecated upstream).

Path arguments are positional, in the order of the path template (`budgets get-limit 3 7` sets `{id}` and
`{limitId}`). Flags are the query parameter name without `[]`, with `_` replaced by `-` (`accounts[]` becomes
`--accounts`). Checked: no operation has two query parameters with the same flag name or one named `batch`, `h` or
`help`.

Appendix A lists every command with its path arguments. The golden file `cmd/internal/compose/testdata/
commands.golden` holds each command with its path arguments, its flags, its operation ID, its method and its
path, so a rename of a command or a flag on a spec upgrade shows up as a reviewed diff (R3-7). Until it is
committed, the same content is in `/private/tmp/claude-501/s/155706425029/scratchpad/naming/commands.golden.tsv`.
Test authors take flags from that file or derive them from `v1.yaml` and `overlay.yaml` by the flag rule.

The 37 groups: `about`, `accounts`, `attachments`, `autocomplete`, `available-budgets`, `batch`, `bills`,
`budget-limits`, `budgets`, `categories`, `chart`, `configuration`, `cron`, `currencies`, `data`, `exchange-rates`,
`insight`, `link-types`, `notifications`, `object-groups`, `piggy-banks`, `preferences`, `preferences-list`,
`recurrences`, `release-notes`, `rule-groups`, `rules`, `search`, `subscriptions`, `summary`, `tags`,
`transaction-journals`, `transaction-links`, `transactions`, `user-groups`, `users`, `webhooks`.

### Syntax

```text
ff3 [global flags] <group> <verb> [flags] [path args...] [inputs...]
```

Global flags (`--url`, `--token`, `--timeout`, `--config`, `--log-level`, `--log-format`) come before the group.
Operation flags come after the verb and before the first positional argument. Go's `flag` package stops at the first
positional argument, so a flag after it counts as a positional argument, which is a usage error for operations
without a body.

```sh
# environment of every example
export FIREFLY_URL=http://firefly:8080       # base URL as in the browser; the CLI appends /api
export FIREFLY_TOKEN=<personal access token>

# list, with query parameters
ff3 accounts list
ff3 accounts list --type asset --page 2 --limit 10
ff3 transactions list --start 2026-01-01 --end 2026-01-31 --type withdrawal
ff3 insight expense-asset --start 2026-01-01 --end 2026-01-31 --accounts 1 --accounts 2
ff3 accounts list --active                # bool: --active, --active=false

# get
ff3 accounts get 42
ff3 budgets get-limit 3 7
ff3 accounts list-transaction --limit 5 42

# create (store): JSON body from stdin or files
echo '{"name":"Checking","type":"asset","account_role":"defaultAsset"}' | ff3 accounts store
ff3 accounts store checking.json savings.json      # one request per file, in order
ff3 accounts store checking.json - savings.json    # "-" is stdin

# update
echo '{"name":"Main checking"}' | ff3 accounts update 42

# read-modify-write: strip the get response to the update schema (field list: ff3 help accounts update)
ff3 accounts get 42 \
  | jq '.data.attributes | {name, iban, notes, active} | del(..|nulls) | .name = "Main"' \
  | ff3 accounts update 42
# without stripping: exit 2, nothing sent, stderr names every unknown field
ff3 accounts get 42 | jq '.data.attributes' | ff3 accounts update 42

# delete
ff3 accounts delete 42

# a JSON-valued query parameter
ff3 data bulk-update-transactions --query '{"where":{"account_id":1},"update":{"account_id":2}}'

# batch: NDJSON envelopes, one request per line
jq -c '{body: .}' accounts.ndjson | ff3 accounts store --batch
printf '%s\n' '{"path":{"id":"42"}}' '{"path":{"id":"43"}}' | ff3 accounts delete --batch
printf '%s\n' '{"query":{"type":"asset","page":1}}' | ff3 accounts list --batch

# attachments: create the record, upload raw bytes, download raw bytes
echo '{"filename":"r.pdf","attachable_type":"TransactionJournal","attachable_id":"5"}' \
  | ff3 attachments store
ff3 attachments upload 7 < r.pdf
ff3 attachments download 7 > copy.pdf

# all pages of a list: loop until meta.pagination.total_pages
page=1
while :; do
  out=$(ff3 transactions list --page "$page")
  echo "$out" | jq -c '.data[]'
  [ "$page" -ge "$(echo "$out" | jq '.meta.pagination.total_pages')" ] && break
  page=$((page + 1))
done

# help (stdout, exit 0)
ff3 help
ff3 help accounts
ff3 help accounts update
ff3 accounts update -h
```

The read-modify-write strip is verified against 6.7.23: `PUT /v1/accounts/{id}` with `name`, `iban`, `notes` and
`active` answers 200, without `type` (section 14).

### Operation Help (1.4.5)

`ff3 help <group> <verb>` and `ff3 <group> <verb> -h` print to stdout and exit 0, in this layout:

```text
Usage: ff3 [global flags] insight expense-asset [flags]

Insight into expenses, grouped by asset account.

Flags:
  --start string
        A date formatted YYYY-MM-DD. (required)
  --end string
        A date formatted YYYY-MM-DD. (required)
  --accounts integer (repeatable)
        The accounts to be included in the results. ...
  --batch
        read NDJSON request envelopes from the inputs, one request per line
```

```text
Usage: ff3 [global flags] accounts update [flags] <id> [input...]

Update existing account.

Arguments:
  <id>
        The ID of the account.

Flags:
  --batch
        read NDJSON request envelopes from the inputs, one request per line

Body fields (JSON from stdin or files):
  account_number
  account_role
  active
  ...
```

Rules:

- Usage line: `Usage: ff3 [global flags] <group> <verb> [flags]`, then the path arguments as `<name>` in path
  order, then `[input...]` for a JSON body or `[input]` for a binary body. Then a blank line, the summary, and a
  blank line.
- `Arguments:` only when the operation has path arguments: one entry per argument: two spaces and `<name>`, then its
  description on the next line, indented by eight spaces.
- `Flags:` when the operation has at least one flag: one entry per query parameter in spec order, then `--batch`
  last if batch mode is supported.
  - Entry line: two spaces, then `--<flag> <type>`. The type words are `string`, `integer`, `number`, or `<element type>
    (repeatable)` for lists. A boolean flag has no type word.
  - Next line, indented by eight spaces: the spec's description on one line, followed for a required parameter
    by a space and `(required)`.
  - For an enum parameter, another eight-space line: `one of: <v1>, <v2>, ...`, all values in spec order on one
    line. A repeatable list of enums (`--types string (repeatable)`) gets the same line with the element enum's
    values (1.4.7; checked: the template reads them from the array's items, in spec order).
  - For a parameter whose API name differs from the flag name (a `[]` suffix or an `_`), a last eight-space line
    (1.4.16, worded in 1.4.23): `batch query key: <API name>`, for example `batch query key: accounts[]` under
    `--accounts integer (repeatable)`, or `batch query key: search_limit` under `--search-limit string`. It names
    the key inside the `query` object of a batch line: `{"query":{"accounts[]":["1","2"]}}`. Flags whose names
    match get no such line.
    - "Envelope key" means `path`, `query` and `body` in the batch errors (`unknown envelope key accounts[]`), so
      1.4.16's `batch envelope key:` sent users to the wrong level.
    - Checked on `feat/usage-hints` (1.4.23): 34 commands print the line, all of them for query parameters (help
      takes them from the query table of the binding, path arguments are positional), and all 34 support
      `--batch`.
  - After `--batch`, operations with a JSON body list `--print-fields` last (1.4.16): the entry line
    `--print-fields`, indented by two spaces, and the description
    `print the fields the body accepts as JSON, send nothing and exit`, indented by eight.
- `Body fields (JSON from stdin or files):` only for JSON bodies: the top-level fields of the body type, one per
  line, indented by two spaces, sorted by name in byte order (1.4.6). oapi-codegen sorts the struct fields of
  every generated type alphabetically (checked: `AccountUpdate`, `RecurrenceUpdate`, `BillStore`), and `body.go`
  takes the names from those `json` tags, so sorted is the order that exists at run time. Fields added by the
  overlay (`liability_direction`, `batch_submission`) sort in like any other. A binary body prints
  `Body: raw bytes from stdin or one file`
  instead.
- Descriptions are printed as the spec has them, trimmed, with inner newlines replaced by spaces; lines are not
  wrapped. Test authors assert on the entry lines (for example `--type string` and `one of: all, asset, ...`),
  which are stable, not on description text.

### Read, Change, Write Back: `--print-fields` (1.4.16)

Approved by the user after v0.1.0. The strict body check stays as it is; the flag only tells a pipe which fields an
operation accepts, so that `jq` can filter a `get` answer automatically.

Which operations: every operation with a JSON body (46, the stores and updates and the other JSON writes). An
operation without a body or with a binary body has no such flag; there the flag is unknown
(`error: invalid flag: flag provided but not defined: -print-fields`, exit 2).

Command and rules:

- `ff3 <group> <verb> --print-fields`, for example `ff3 accounts update --print-fields`.
- It takes no path argument, no input, no `--batch` and no query flag. Anything else is a usage error, exit 2:
  `error: usage error: accounts update: --print-fields takes no other flags or arguments, see 'ff3 help
  accounts update'`. `--print-fields=false` counts as absent: the operation runs normally.
- Global flags and the `FIREFLY_*` settings are loaded as usual and can fail as usual (for example an invalid
  `FIREFLY_TIMEOUT`). Only `url` and `token` may be absent: nothing is sent.
- Where it lives (1.4.17): the flag is defined in `config.LoadOperation`, like `--batch`, and carried in
  `cli.Invocation`. The shape is computed in the adapter. The handler prints it before `svc.Check()` and before
  any input is read.
- Output: one line of compact JSON on stdout, object keys sorted in byte order, followed by a newline; exit 0.

Output format, the field shape of the body type:

- An object becomes an object of its fields; each field's value is the shape of that field.
- An array becomes a list with one element, the shape of its items.
- A pointer `*T` has the shape of `T`.
- A type that is already being walked (a recursive type) renders as `true` at the inner place.
- Everything else becomes `true`: strings, numbers, booleans, enums, unions (`oneOf`), maps with free keys
  (`additionalProperties`) and raw JSON. A body that is itself such a map (`exchange-rates store-by-pair`) prints
  `true`: there is nothing to filter.
- The shape comes from the generated body type, by the same reflection walk as the strict body check, so fields
  added by the overlay are included. The adapter renders it once into the descriptor (`BodyShape`, JSON text).

```text
$ ff3 rules update --print-fields
{"actions":[{"active":true,"order":true,"stop_processing":true,"type":true,"value":true}],"active":true,...}
```

The pipeline, with a `keep` function for `jq` whose text `docs/scripting.md` gives; that page text comes with the
`--print-fields` pull request. Checked live on 6.7.23 with shapes
derived from the vendored spec plus the overlay, for accounts (asset and liability), transactions with two splits,
rules (adding a trigger) and recurrences (changing a nested amount); all answered 200, and a following `get`
showed the change:

```sh
KEEP='def keep($s):
  if ($s | type) == "object" and type == "object" then
    with_entries(select(.key as $k | $s | has($k)) | .key as $k | .value |= keep($s[$k]))
  elif ($s | type) == "array" and type == "array" then map(keep($s[0]))
  else . end;
def clean: del(..|nulls) | del(.. | select(. == ""));'

# accounts: the server refuses virtual_balance "0", so drop it in that case
ff3 accounts get 42 \
  | jq --argjson s "$(ff3 accounts update --print-fields)" "$KEEP"'
      .data.attributes | keep($s) | clean
      | if .virtual_balance == "0" then del(.virtual_balance) else . end
      | .name = "Main"' \
  | ff3 accounts update 42

# transactions: choose a split by its journal id, never by its index
ff3 transactions get 7 \
  | jq --argjson s "$(ff3 transactions update --print-fields)" "$KEEP"'
      .data.attributes | keep($s) | clean
      | .transactions |= map(if .transaction_journal_id == "12" then .description = "Rent" else . end)' \
  | ff3 transactions update 7

# transactions, a new category by name for one split: drop its ID first, or the ID wins
ff3 transactions get 7 \
  | jq --argjson s "$(ff3 transactions update --print-fields)" "$KEEP"'
      .data.attributes | keep($s) | clean
      | .transactions |= map(if .transaction_journal_id == "12"
          then del(.category_id) | .category_name = "Rent" else . end)' \
  | ff3 transactions update 7

# rules: triggers and actions are replaced by the update; their ids are not part of the body.
# An action without a value (clear_notes) needs the key "value", so the actions go back exactly as returned.
ff3 rules get 3 \
  | jq --argjson s "$(ff3 rules update --print-fields)" "$KEEP"'
      .data.attributes | keep($s)
      | if has("actions") then (del(.actions) | clean) + {actions} else clean end
      | .triggers += [{"type":"amount_more","value":"1"}]' \
  | ff3 rules update 3

# rules, only the triggers: an update with just {triggers} leaves everything else as it is
ff3 rules get 3 \
  | jq --argjson s "$(ff3 rules update --print-fields)" "$KEEP"'
      .data.attributes | keep($s) | {triggers} | clean | .triggers += [{"type":"amount_more","value":"1"}]' \
  | ff3 rules update 3

# recurrences: the transactions keep their ids, which the update needs
ff3 recurrences get 5 \
  | jq --argjson s "$(ff3 recurrences update --print-fields)" "$KEEP"'
      .data.attributes | keep($s) | clean | .transactions[0].amount = "4"' \
  | ff3 recurrences update 5
```

What the shape cannot solve, found live and kept in section 14:

- The answer nests the object under `.data.attributes`; the body does not. Every pipeline starts with
  `.data.attributes`. This holds for every `get` whose `update` shares the object, the four proven ones included.
- Values the server refuses although the field is allowed:
  - `virtual_balance: "0"` on asset and liability accounts (422 `The value must be more than zero.`);
  - empty strings, for example `description: ""` of a recurrence (422 `The description must be at least 1
    characters.`). `clean` drops them, together with nulls, which the server also refuses in several fields
    (section 7, input rules).
  - A field that must be cleared cannot be cleared this way; the user writes the value the server documents.
- Order: the splits of a `transactions get` answer are not in the order they were stored, so a split is chosen by
  `transaction_journal_id`.
- Rule actions without a value (1.4.21, checked live): `clear_notes` and similar actions come back with
  `"value": ""`, and the server needs the key. Without it, store and update answer 500 `Undefined array key
  "value"`. So the rules recipe applies `clean` to everything except `actions`, or sends only `{triggers}`.
  - 1.4.22, checked live: `"value": null` is accepted and stored as `""`, so 6.7.23 never returns a null value.
    The recipe still drops no null inside `actions` (an earlier `del(..|nulls)` before `{actions}` is gone), so a
    later server that returns `null` cannot turn it into a missing key. `if has("actions")` keeps a body without
    actions from gaining `"actions": null`.
  - Triggers need no exemption: a trigger stored without a value (`has_no_category`) comes back as
    `"value": "true"`, never `""` or `null`, and goes back unchanged. A trigger sent with `"value": ""` is refused
    with 422 (`must be at least 1 characters`), and one without `value` is stored; both recipes passed live with
    it, a negated trigger and a `clear_notes` action.
- Trigger order (1.4.22, checked live): on store the server numbers triggers in array order and ignores a given
  `order`. The first title-only update can renumber them (`1, 2` became `1, 3`); later ones change nothing. Type,
  value, negation and the sequence stay, so nothing is lost and no recipe step is needed.
- An ID wins over a name (1.4.21, checked live): after `keep`, a split still has `category_id`, so a new
  `category_name` is ignored without an error; the same holds for `destination_id` against `destination_name`,
  `source_id`, `budget_id`, `bill_id` and the like. To change by name, drop the ID first, inside the `map` that
  chooses the split (recipe above; checked live in 1.4.22: only the chosen split changed). A `map` without the
  `if` renames every split.
- Rule triggers with `prohibited` ("is not"): `RuleTriggerUpdate` lacks the field, although the server reads it
  on update as on store. Without the overlay entry of section 14, `keep` drops it, the update succeeds, and the
  rule means the opposite (checked live: `true` became `false`). The entry is a `fix:` commit of the
  `fix/strict-input-and-answers` pull request (1.4.22); with it the recipe keeps `prohibited` (checked live).
- The CLI does not run `jq`, and does not filter itself: the user chose strict bodies, and a filtering mode would
  be a second, loose input path.

Batch mode: `--print-fields` with `--batch` is the usage error above. A batch pipe filters each line with the same
`jq` program, using `jq -c` and `{path: {id: .data.id}, body: (... )}` around it.

### Input Rules (Single Run)

| Operation kind | Inputs | Without inputs |
| --- | --- | --- |
| no body | none allowed; an extra positional argument is a usage error | stdin is not read |
| JSON body | files and `-`; each is one JSON document and one request | stdin |
| binary body (upload) | exactly one, streamed, no size limit | stdin |

- JSON inputs: all inputs are read and checked strictly (section 5) before the first request is sent. Each input is
  limited to 10 MiB (`cli.WithMaxBytes`). A failing check is a usage error (exit 2) and nothing is sent. The message
  names the input and every unknown field:
  `error: usage error: -: invalid request: unknown fields: balance_difference, created_at, ...` (format below).
- Dates are not checked locally (section 5): a plain `2028-01-05` in a `date-time` field is sent unchanged, and the
  server decides.
- Explicit `null` passes the strict check and is sent unchanged; the CLI never drops it. But 6.7.23 rejects `null`
  in several fields the spec marks nullable (checked by the test author):
  - `budgets update` with `"auto_budget_type": null` answers 422 `The selected auto budget type is invalid.`;
  - `bills` with `"end_date": null` answer 422;
  - `piggy-banks` with `"object_group_id": null` answer 422.
  Read-modify-write pipes therefore drop nulls as well as unknown fields: `jq '... | del(..|nulls)'` (example in
  the syntax section above). A field that must be cleared is sent with the value the server documents for clearing
  it, not with `null`.
- Stdin as an interactive terminal is a usage error.
- How "before the first request" works (1.4.9): the handler reads every JSON input into memory (at most 10 MiB
  each), then calls `svc.Validate` once per input with a reader over its bytes, and only then calls `svc.Call` per
  input with a new reader over the same bytes.
  - Stdin is read once, into memory, like any other input.
  - Memory grows with the number of inputs. Many or large inputs belong in batch mode, which validates and sends one
    line at a time.
  - An upload is read only at its start in advance (1.4.19): `Validate` gets the path and query values with no
    body. Before the request, the handler reads the first bytes of the input, so that an unreadable input, such as
    a directory, is reported before anything is sent. `Call` then streams those bytes and the rest from stdin or
    the file; nothing is buffered as a whole. An empty input is still sent; the server rejects it (section 7,
    rejected uploads).
- Requests are then sent in input order; the first failing request stops the run with exit code 1, and the results
  of earlier requests are already on stdout.

### Output Rules

| Result kind (from the port) | stdout |
| --- | --- |
| JSON | the body as received, plus a newline if missing; nothing if it does not parse (1.4.33) |
| binary (download, `data export-*`, a declared non-JSON type) | the body bytes unchanged |
| empty | nothing |
| any error | nothing |

A JSON body over 64 MiB after a successful response (reservation 3): stdout gets nothing, stderr gets
`error: response too large: JSON body over 64 MiB, not shown (the request was applied)`, and the exit code is 1,
not 2, because the request was sent and applied.

A JSON body that does not parse after a successful response prints nothing either; see "Answers That Do Not Parse"
below.

Error messages on stderr. All API errors exit 1; the kind word comes from the domain error, never from a status
number:

| Domain error | stderr |
| --- | --- |
| `ErrUnauthorized` | `error: firefly api: unauthorized: <message>`, plus `; check FIREFLY_TOKEN` (below) |
| `ErrForbidden` | `error: firefly api: forbidden: <message>` |
| `ErrNotFound` | `error: firefly api: not found: <message>` |
| `ErrRejected` | `error: firefly api: rejected: <message>`, then one line per field (below) |
| `ErrRedirected` | `error: firefly api: redirected; check FIREFLY_URL (for example http against https)` |
| `ErrServer` | `error: firefly api: server error: <message>` |
| `ErrUnexpected` | `error: firefly api: unexpected response: <message>` |
| `ErrTransport` | `error: transport: <wrapped transport error>` (no `firefly api:` prefix) |

- `<message>` is the server's `message` text when the body has one: a JSON body with a non-empty string field
  `message`. A message is never taken from HTML or other bodies.
- Without a usable message (1.4.4), the line ends after the kind word, with no trailing `: <message>`:
  `error: firefly api: not found`, `error: firefly api: server error`, `error: firefly api: rejected`, and so on.
  Seen on 6.7.23: an upload the server rejects by content sniffing (an empty file, some byte prefixes such as
  image/x-tga) answers 422 with the body `[]`.
- Downloads and exports send `Accept` with JSON first (section 10), so their errors carry a message (rechecked in
  1.4.13):
  - `attachments download` with an unknown id: `error: firefly api: not found: Resource not found`;
  - a record without an uploaded file: `error: firefly api: server error: Internal Firefly III Exception: 200000:
    File has not been uploaded (yet).`;
  - `data export-piggies` once a piggy bank exists: `error: firefly api: server error: Internal Firefly III
    Exception: [b] Piggy bank repetitions are EOL.`.
- A rejection without an `errors` object prints no field lines. The 422 `[]` case gives exactly
  `error: firefly api: rejected`, exit 1. In batch lines, `error` is the kind word and `fields` is absent.
- Rejected uploads (1.4.16): for an operation with a binary body, a rejection without a message gets a hint. The
  server answers a literal `[]` and writes the reason only to its log (checked in its code), so nothing is dropped:
  `error: firefly api: rejected; the server gives no reason, for example an empty file or a file type it does not
  accept` (exit 1, for `ff3 attachments upload 7 < /dev/null`). Uploads have no batch mode, so there is no
  batch form.
- Answers in a format the operation does not return (1.4.16, widened in 1.4.17): a 2xx answer with a body is
  accepted only when it is JSON, or when its content type is one of the operation's declared non-JSON 2xx types.
  Any other answer is kind `unexpected`, and nothing goes to stdout. Typical cause: `FIREFLY_URL` points to another
  web server, or to a login or proxy page in front of Firefly III.
  - A JSON answer is one with the content type `application/json` or a `+json` type, or one without a content
    type whose body parses as JSON.
  - Content types are compared by media type only, without parameters: `application/json; charset=utf-8` is
    `application/json`, and `text/html; charset=utf-8` is `text/html`.
  - Single run, exit 1: `error: firefly api: unexpected response: the server answered in a format this command
    does not return (for example a web page); check FIREFLY_URL`. Examples: `FIREFLY_URL=https://example.com
    ff3 about get`, and `ff3 data export-transactions --start 2026-07-01 --end 2026-07-31 > july.csv`
    against a login page, which no longer saves the page and exits 0.
  - Batch line: `{"input":"-","line":1,"result":"failed","kind":"unexpected","error":"the server answered in a
    format this command does not return (for example a web page); check FIREFLY_URL"}`.
  - Who words it: the adapter sets a domain fact, `port.ResponseError.UnexpectedFormat` (kind `ErrUnexpected`), and
    leaves `Message` empty; `Message` stays the text of the API. The handler words the line, as for the
    `check FIREFLY_TOKEN` hint. No content type crosses the port (C6). The status, and whether the answer is an
    HTML page, are logged at debug level; the content type itself is not, because it is text of the server and can
    hold a token.
  - No exception is needed (checked live on 6.7.23 in 1.4.17):
    - all 10 exports answer `application/octet-stream`;
    - `attachments download` answers `application/octet-stream` for every uploaded file, also for an HTML file (and
      for text, PNG and PDF);
    - `configuration get` answers only `application/json`, also with a form type in `Accept`.
    So no operation legitimately answers with a web page, and with the rule above a web page fails on every
    operation:
    - a JSON-only operation accepts JSON only;
    - a download or export accepts `application/octet-stream` (and JSON);
    - `configuration get` accepts JSON and the declared form type.
  - Nothing that works today breaks:
    - with the overlay, the 248 operations are 201 JSON-only, 35 without a declared body (34 from the spec plus
      `testNotification`), the 11 downloads and exports, and `configuration get`;
    - the operations that declare no body answered 204 without one (checked live in 1.4.16);
    - `currencies set-primary` declares JSON through the overlay;
    - an empty answer stays kind `empty`.
    The full e2e run of all 248 operations against 6.7.23 is the proof that no working operation breaks; the fix
    pull request is merged only with it green.
- The field lines of a rejection are indented by two spaces, one per field and message:
  `name: The name has already been taken.` Order (1.4.5): fields sorted by name in byte order; the messages of one
  field in the server's order. So two messages on `transaction_currency_id` give two consecutive lines in the order
  the server sent them. The batch `fields` object keeps each field's messages in the same server order.
- The adapter logs method, path template, status and duration at debug level, never headers (section 9). None of
  it crosses the port (C6).
- The `check FIREFLY_TOKEN` hint (1.4.12) is added only when the server's message is exactly `Unauthenticated.`,
  Laravel's text for a failed authentication. That text covers a wrong token, and also a wrong cron token and an
  unknown webhook id (section 14), which the CLI cannot tell apart. Other 401 messages such as
  `This action is unauthorized.` get no hint.
- Where the hint is decided (1.4.14, as implemented): the adapter compares the server's original message, before
  redaction, and sets `port.ResponseError.Unauthenticated` for `ErrUnauthorized` when it is `Unauthenticated.`.
  The handler reads that field, never the message text.
  - Reason: redaction could change the message. A very short token, for example `e`, would turn `Unauthenticated.`
    into `Unauth[token]nticat[token]d.` and lose the hint exactly when the token is wrong.
  - The field fits the port's domain terms (C6): it says that the credentials were not accepted, not which HTTP
    status or header said so.
- Bulk update example (1.4.12): 6.7.23 accepts only `account_id` in both `where` and `update`, as numbers; other
  keys give 422.

### Answers That Do Not Parse (1.4.33)

```mermaid
graph LR
    A[successful JSON answer] --> R{read to its end?}
    R -->|no| T["transport: ..., exit 1"]
    R -->|over 64 MiB| L["response too large: ..., exit 1"]
    R -->|yes| V{valid JSON?}
    V -->|yes| O["stdout: body as received, exit 0"]
    V -->|no| E["response body is not valid JSON, ..., exit 1"]
```

A single run whose answer has the result kind JSON and does not parse prints nothing on stdout, exits 1, and
writes to stderr:

```text
error: response body is not valid JSON, not shown (the request was applied)
```

- What parses: exactly one JSON value, with white space around it, as `json.Valid` decides; the same check as in
  batch mode. Checked with a stub server:

  | Body with a JSON content type | Single run until 1.4.32 | Since 1.4.33 |
  | --- | --- | --- |
  | cut off, two values, text after the value, a web page, only white space | printed, exit 0 | error, exit 1 |
  | a byte order mark, a raw control character in a string | printed, exit 0 | error, exit 1 |
  | nested deeper than 10,000 levels (limit of `encoding/json`) | printed, exit 0 | error, exit 1 |
  | bytes in a string that are not valid UTF-8 | printed unchanged, exit 0 | the same |
  | `null` or any other single value | printed, exit 0 | the same |
  | nothing | kind empty, exit 0 | the same |

- Wording: the text of the batch line plus the ending of the "response too large" error, so that no third style
  appears.
  - `(the request was applied)` means that the server reported success. The words stand in exactly these two errors
    of a single run, and a script that finds them must not repeat the request.
  - The reverse does not hold. After `transport: ...`, `write output: ...`, `close response: ...`,
    `firefly api: server error` and `firefly api: unexpected response`, the request may have been applied too, so
    check in Firefly III before repeating a booking.
  - It is used for reads too, as in the "response too large" error: the handler does not know whether an operation
    changes something, and for a read the words do no harm.
  - No `firefly api:` prefix: like "response too large", the error comes from the handler and not from a
    `port.ResponseError`. The prefix does not mark only failures that the server reports; it also stands before
    `unexpected response` after a 2xx answer.
  - No `check FIREFLY_URL`: the declared format is the right one, and the hint would suggest sending the request
    again.
- The text is fixed. It holds no part of the body, no position and no parser message, because a parser message
  quotes characters of the body. Nothing about the body is logged either.
- With several JSON inputs, the run stops as after any other error. The answers before are on stdout, the request
  with the broken answer was applied, and the inputs after it are not sent. The error does not name the input; a
  script that must know it sends one input per run or uses `--batch`.
- Where: the handler (`writeJSON`), next to the size check, with the existing `errInvalidJSON`. The port, the domain
  and the adapter do not change.
  - Rejected: a check in the adapter. It would have to hold the body in memory there and need a new error in the
    port, and a batch line would need that error turned back into `result: "ok"`.
- Order: a read error first, then the size, then the check. An answer that breaks off visibly (fewer bytes than
  announced, or an unfinished chunked answer) stays `transport: ...`; only an answer that looks complete gets here.
- Memory: unchanged. A JSON answer was already read as a whole, at most 64 MiB, before the first byte is written;
  it was never streamed. The check needs no second copy. Measured with a 60 MiB answer: the same peak
  memory before and after, and about 0.03 s more user time. Over 64 MiB, the size error comes without a check.
- An empty 200 with a JSON content type stays a success, although an empty body is not valid JSON. This is
  a deliberate choice: the port reports it as kind `empty`, like a 204, and a batch line shows `ok`. A script that
  needs the answer checks that it is not empty.
- Unchanged: batch lines; empty answers; answers of kind binary, which are streamed and never checked, also if their
  content looks like JSON; answers in a format the operation does not return, also one without a content type that
  does not parse (`check FIREFLY_URL`). A download that is answered with a JSON content type has the kind JSON and
  is checked.
- Costs, accepted:
  - The broken body can no longer be seen with `ff3`, for example a PHP warning in front of the JSON. Another
    client, such as `curl`, shows it.
  - In a pipe without `pipefail`, `jq` used to fail on the broken body; now it gets no input and succeeds, as after
    every other error of `ff3` (`docs/scripting.md` "Notice errors in a pipe").
- User documentation: `docs/reference.md`, `docs/scripting.md` and `docs/known-limits.md` are updated in the same
  pull request. `docs/reference.md` needs:
  - a row for the error in the table "Running a command";
  - "an answer cannot be shown" among the reasons for exit code 1;
  - the broken answer in the paragraph of "Output" about answers over 64 MiB;
  - the statement that after code 1 the failed request itself may have been carried out, not only earlier ones.

### Usage-Class Errors on stderr (1.4.2)

One format for every error that exits 2. The main prints `error: <err>`, as the template does, and the message of
`err` starts with the text of the most specific `apperror` sentinel it wraps:

- Build: `fmt.Errorf("%w: <detail>", apperror.ErrUsage)`, or `fmt.Errorf("%w: %w", apperror.ErrConfig, cause)`
  when a port error is the cause. Never wrap the sentinel behind other text, so that `errors.Is(err, sentinel)`
  holds and the text starts with the sentinel's message.
- Sentinel texts (from `internal/apperror`): `usage error`, `invalid flag`, `invalid configuration`,
  `invalid value`.
- `LoadCLI` errors keep the template's `load configuration:` prefix (global flags, settings, config file).
  `LoadOperation` errors and handler errors are returned without a prefix, like the dispatcher's errors today.
- Port causes have fixed texts: `port.ErrNotConfigured` is `firefly not configured`; `port.InvalidRequestError`
  prints `invalid request: <reason>` and matches `port.ErrInvalidRequest`. Its `Reason` is what batch lines report.

Exact wordings (stderr, one line, exit 2). `<group> <verb>` is the command as typed:

Built in `LoadOperation`: missing and extra positional argument, unknown operation flag, unknown and missing verb.
Built in `LoadCLI`: unknown global flag. Built from an adapter error by the handler: empty token or URL, invalid
JSON input, invalid parameter value. The wordings (the order below is not a precedence; that is the reporting
order further down):

```text
error: usage error: configuration get-single: missing argument <name>, see 'ff3 help configuration get-single'
error: usage error: configuration get-single: unexpected argument "x", see 'ff3 help configuration get-single'
error: invalid flag: flag provided but not defined: -bogus
error: usage error: unknown command "accounts frob", see 'ff3 help accounts'
error: usage error: no command given, see 'ff3 help accounts'
error: load configuration: invalid flag: flag provided but not defined: -bogus
error: invalid configuration: firefly not configured: token is empty; set FIREFLY_TOKEN or --token
error: invalid configuration: firefly not configured: url is empty; set FIREFLY_URL or --url
error: usage error: <input>: invalid request: <reason>
error: usage error: accounts list: --type: invalid value "bogus", expected one of all, asset, cash, expense, ...
error: usage error: autocomplete get-accounts: --types: invalid value "bogus", expected one of all, asset, ...
error: usage error: accounts list: --page: invalid value "abc", expected integer
error: usage error: insight expense-asset: missing flag --end, see 'ff3 help insight expense-asset'
error: usage error: insight expense-asset: missing flags --start, --end, see 'ff3 help insight expense-asset'
error: usage error: <input>: invalid request: no JSON value
```

More usage wordings (1.4.4), also built in `LoadOperation`, which knows the operation's body and result kinds:

```text
error: usage error: attachments upload: --batch not supported, see 'ff3 help attachments upload'
error: usage error: attachments upload: unexpected argument "b.bin", see 'ff3 help attachments upload'
error: usage error: accounts get: unexpected argument "--date", see 'ff3 help accounts get'
error: usage error: accounts list: --type not supported with --batch, see 'ff3 help accounts list'
error: usage error: accounts list: --type given more than once, see 'ff3 help accounts list'
```

- `--batch` given twice is accepted (1.4.13, as implemented): it is our own boolean flag, not a scalar parameter of
  the spec, and repeating it cannot change what is sent. The repeated-flag rule below applies to spec parameters
  only.
- A query flag together with `--batch` (1.4.12, as implemented): all given query flags are named, in spec order,
  separated by a comma and a space: `--type, --page not supported with --batch`.
- Repeated scalar flag (1.4.12): a flag that takes one value (string, integer, number or boolean in the spec) may be
  given once. Given more than once, `LoadOperation` fails with the line above (for
  `data export-transactions --accounts 1 --accounts 2`: `data export-transactions: --accounts given more than once`),
  before any request; list flags
  (`(repeatable)` in help) are not affected. Reason: `data export-transactions --accounts` is a scalar string
  (`"1,2,3"`), and keeping only the last value would silently export the wrong data. In batch mode, an array for a
  scalar parameter fails the line with `query accounts: expected one value, got 2`.

- `--batch` is not supported for operations with a binary body (upload) or with binary results only (download, the
  10 exports). The check happens before any input is read.
- Upload takes at most one input; a second one is an unexpected argument, with the same wording as any other extra
  positional argument.
- A flag after a positional argument: Go's `flag` package stops at the first non-flag argument, so `--date` stays
  positional. `LoadOperation` rejects every positional argument that starts with `-` (except `-` itself, which is
  stdin) as an unexpected argument, also for operations with a body. Without this dash rule,
  `accounts update 42 --x` would try to open a file named `--x`. A file whose name starts with `-` is passed as
  `./-name`, or after `--`.
- Which text such an argument gets (1.4.16, simplified in 1.4.27; exact texts in "Usage Hint Texts"):
  - Principle: the hint names the reason why this argument is refused. Other mistakes in the same command line get
    their own message afterwards; that next message is true, so it is accepted. Example: after
    `accounts list --limit 2 x --limit 3` the hint says flags go before arguments, and once moved the next message
    is `--limit given more than once`. Where a hint could only lead into a message about the moved flag itself,
    there is no hint.
  - Name: the argument without one leading `-` or `--`, cut at the first `=`. If nothing is left, or what is left
    starts with `-` or `=`, it has no name; this is the flag package's own syntax rule.
  - The rule, first match wins:

    | Name | Text |
    | --- | --- |
    | `h`, `help` | "flags go before arguments" |
    | a query flag of the operation | "flags go before arguments" in a single run; plain in batch mode |
    | a global flag (`config`, `log-level`, `log-format`, `url`, `token`, `timeout`) | "global flags go before ..." |
    | anything else, `batch` and `print-fields` included | plain |

  - Why `--batch` and `--print-fields` are plain: moved, each depends on the rest of the command line. `--batch`
    turns path arguments into inputs (`accounts update --batch 42` reads a file named `42`), fails for operations
    without batch support (`--batch not supported`) and for query flags given before it
    (`accounts list --type asset x --batch`: `--type not supported with --batch`). `--print-fields` takes nothing
    else. A query flag in batch mode, moved, gives `--page not supported with --batch`. The plain text names the
    argument and the help and guesses nothing.
  - No operation flag has the name of a global flag today (checked on `commands.golden`); if one ever does, the
    operation's row wins, because it is true for that operation.
  - Guard (1.4.24): a unit test in `cmd/internal/compose/firefly_golden_test.go` (tag `unit`), next to the golden
    test, uses the specs its suite already builds as `RunCLI` does (`handler.FireflySpecs` over the operations of
    the real adapter). It fails if a flag name is one of the global flags, so a spec upgrade cannot hide a global
    flag unnoticed. The names come from a function that `config` exports, `config.GlobalFlags()`: the flags of
    `internal.RegisterCLI` in definition order. `checkExtra` uses the same function, so the test and the hint
    cannot drift apart.
  - Examples of the plain text: an unknown flag (`--x`), a negative number (`-5`), a file named `-neg.csv`, and
    `--` itself after an argument (`accounts get 42 --`). A `./-name` hint for files is left out on purpose: it
    would be wrong for `-5` and for typos of flags.
  - Where: `misplacedFlag`, called by `checkExtra` in `cmd/internal/compose/config/operation.go`, with the spec
    and the invocation. It does not look into the flag set: it checks only `h`, `help` and the query flags of the
    spec (the latter only outside batch mode), then the names of `config.GlobalFlags()` (above); everything else
    is plain, so `--batch` and `--print-fields` need no exclusion. `flag` stays under `cmd`, and no layer gains an
    import.
  - After `--` nothing changes: every argument is literal, and an extra one gets the plain text
    (`ff3 tags get -- -x -y`: `unexpected argument "-y"`).
  - Not changed: a flag that is not defined, given before the arguments
    (`ff3 accounts get --timeout 5s 42`), keeps the flag package's text
    `error: invalid flag: flag provided but not defined: -timeout`. It is true, and adding the hint there would mean
    parsing the flag package's error text.
- After `--` (1.4.9), every argument is positional and taken literally, even one that starts with `-`: Go's
  `flag` package stops at `--` and drops it. `LoadOperation` sees whether flag parsing ended at `--` and then skips
  the leading-dash rule. So `ff3 tags get -- -x` reads the tag named `-x`.
- Boolean flags (1.4.9): `--unused` sends `unused=true`, `--unused=false` sends `unused=false`, and leaving the flag
  out sends nothing. The same holds for `--apply-rules`, `--active` and every other boolean query flag. The server
  then decides: `batch finish` applies rules only for the value `true`.
- Query and path value errors (1.4.5) are found by `binding.go`. The adapter returns them as
  `port.InvalidRequestError{Param, Reason}`, with the API parameter name in `Param`, and the handler prints the flag
  name. The value list of a query enum comes from the descriptor, in spec order, written out in full on one line.
  Type words: `integer`, `number`, `boolean`. In batch lines the reason names the API parameter instead:
  `query type: invalid value "bogus", expected one of ...`.
- Missing required query values in batch lines (1.4.8): in batch mode the query comes from the envelope, not from
  flags, so `LoadOperation` cannot check it. `binding.go` checks every required query parameter for presence before
  it binds any value. The reason names all missing ones in spec order: `missing query parameter end`, or
  `missing query parameters start, end`. So the runtime's own text (`query parameter 'end' is required`) never
  reaches the user. In a single run the flags were already checked by `LoadOperation`, so this case cannot occur
  there.
- A path argument whose value fails its type (an integer path parameter) reads
  `error: usage error: budgets get-limit: <limitId>: invalid value "x", expected integer`. Path enums are not
  checked (section 5).
- Reporting order (1.4.6): one usage error per run, the first that applies, in this check order:
  1. unknown or missing verb;
  2. flag syntax (an unknown flag, a missing flag value, a scalar flag given more than once, `--print-fields` with
     anything else);
  3. `--batch` not supported, then a query flag or path argument given together with `--batch`
     (`--type not supported with --batch`; 1.4.13, as implemented);
  4. positional arguments: a missing path argument, then an unexpected argument (including one starting with `-`);
  5. missing required flags, all of them in one message, in spec order (`missing flag --end` for one,
     `missing flags --start, --end` for several);
  6. settings: `svc.Check()` (`firefly not configured: token is empty`, exit 2), before any input is read (1.4.9);
  7. reading (1.4.10): all inputs of a single run are read into memory, in input order, before any `Validate`. The
     first input that cannot be opened or is larger than 10 MiB stops the run with exit 1, even when an earlier
     input would fail its check. Operations without a JSON body skip this step;
  8. value checks through `svc.Validate`: path arguments in path order, then query values in spec order, the first
     failing one; an empty flag value is one of them (`--date: empty value; leave it out to send no filter`,
     1.4.17: it is refused in `Validate`, not with the flag syntax);
  9. JSON inputs in input order, the first failing input, with all its duplicate keys or, without duplicates, all
     its unknown fields.
  So an extra positional argument together with a missing flag reports the unexpected argument.
- `-bogus` is how Go's `flag` package names the flag, whatever the number of dashes typed.
- The unknown-verb and missing-verb wordings mirror the dispatcher's `unknown command "nope", see 'ff3 help'`
  and `no command given, see 'ff3 help'`.
- Test patterns: assert the full line for the fixed cases, and the prefix up to `invalid request:` plus the field
  names for the JSON cases.

### Usage Hint Texts (1.4.23)

The exact texts of the usage hints, for the tests, the help and `docs/reference.md` and `docs/scripting.md`. The
rules behind them are in "Input Rules", "Operation Help" and section 9. Every line goes to stderr; stdout stays empty.
Each `error:` message is one line; below, a longer one is wrapped at a space, and the continuation is indented by
four spaces.

Help line of a flag whose API name differs, eight spaces deep, after the description and `one of:` lines:

```text
  --accounts integer (repeatable)
        Limit the testing of the rule group to these asset accounts or liabilities. ...
        batch query key: accounts[]
```

Argument after the arguments (exit 2), for the three cases of "Input Rules":

```text
$ ff3 accounts get 42 --date 2026-01-01
error: usage error: accounts get: unexpected argument "--date"; flags go before arguments,
    see 'ff3 help accounts get'
$ ff3 accounts get 42 --timeout 5s
error: usage error: accounts get: unexpected argument "--timeout"; global flags go before the command,
    see 'ff3 help'
$ ff3 accounts get 42 --x
error: usage error: accounts get: unexpected argument "--x", see 'ff3 help accounts get'
```

- The global case points to `ff3 help`, because that help lists the global flags and the operation's help does
  not.
- Further plain cases: `-5`, `-neg.csv`, `--` after an argument, and every extra argument after `--`.
- `--help` and `-h` after an argument get the first text; `--batch` and `--print-fields` always the plain text.
  Rule table: "Input Rules".
- Batch mode, after the inputs: a query flag gets the plain text; `-h` and `--help` the first text, a global flag
  the second:

```text
$ ff3 accounts list --batch in.ndjson --page 2
error: usage error: accounts list: unexpected argument "--page", see 'ff3 help accounts list'
```

`--print-fields` after an argument (1.4.25), with its neighbours. Before 1.4.25 the first three rows got
`unexpected argument "--print-fields"; flags go before arguments, see 'ff3 help accounts update'`:

| Command line | Text from 1.4.25 on |
| --- | --- |
| `accounts update 42 --print-fields` | `unexpected argument "--print-fields", see ...` (changed) |
| `accounts update 42 in.json --print-fields` | `unexpected argument "--print-fields", see ...` (changed) |
| `accounts update --batch in.ndjson --print-fields` | `unexpected argument "--print-fields", see ...` (changed) |
| `accounts update 42 --batch --print-fields` | `unexpected argument "--batch", see ...` (changed in 1.4.27) |
| `accounts update --print-fields 42` | `--print-fields takes no other flags or arguments, see ...` (unchanged) |

- New text in full:
  `error: usage error: accounts update: unexpected argument "--print-fields", see 'ff3 help accounts update'`.
- The fourth row names `--batch`, the first argument with a dash, which gets the plain text since 1.4.27.
- Where: nothing in `misplacedFlag` names `--print-fields`; it is plain because the function checks only `h`,
  `help`, the query flags and the global flags ("Input Rules"). The tests go with the commit
  `feat: print the body fields of an operation`, because the flag does not exist before it.
- Tests: none of the existing ones changes (`git grep` on the branch found no assertion of the hint for
  `--print-fields`). New:
  - `operation_test.go`, next to "--print-fields stands alone": the three changed rows, plain text; with the
    feature commit, like the other unit tests of that branch;
  - `test/e2e/print-fields_test.go` `TestUsage`: `accounts update <id> --print-fields`, plain text; in the test
    commit `test(e2e): cover the body fields of an operation and their pipelines`.

Duration without a unit (exit 2), the same reason from all three sources; `5` and `1m30` alike:

```text
$ ff3 --timeout 1m30 about get
error: load configuration: invalid flag: invalid value "1m30" for flag -timeout: missing unit;
    give a unit, for example 30s or 2m
$ FIREFLY_TIMEOUT=1m30 ff3 about get
error: load configuration: invalid value: env FIREFLY_TIMEOUT: "1m30": missing unit;
    give a unit, for example 30s or 2m
$ ff3 --config <path> about get          # with timeout: 1m30
error: load configuration: config file <path>: invalid value: timeout: "1m30": missing unit;
    give a unit, for example 30s or 2m
```

Rejected upload without a reason (exit 1, unchanged since 1.4.16):

```text
$ ff3 attachments upload 7 < /dev/null
error: firefly api: rejected; the server gives no reason, for example an empty file or a file type
    it does not accept
```

Old and new texts (1.4.16 to 1.4.23):

| Case | 1.4.16 | 1.4.23 |
| --- | --- | --- |
| help line | `batch envelope key: accounts[]` | `batch query key: accounts[]` |
| operation flag after an argument | `...; flags go before arguments, see ...` | unchanged |
| global flag after an argument | `...; flags go before arguments, see ...` | `...; global flags go before ...` |
| other argument with a dash | `...; flags go before arguments, see ...` | `unexpected argument "--x", see ...` |
| environment duration | `FIREFLY_TIMEOUT: "5" has no unit; ...` | `FIREFLY_TIMEOUT: "5": missing unit; ...` |
| config file duration | `timeout: 5 has no unit; ...` | `timeout: "5": missing unit; ...` |
| flag duration | `... for flag -timeout: missing unit; ...` | unchanged |

Files on `feat/usage-hints` that hold an old text (1.4.24: `git grep` for `flags go before`, `has no unit`,
`missing unit`, `ErrNoUnit`, `batch envelope key` and `envelope key` in `test`, `cmd` and `internal`; this is the
complete list):

| File | Line | Change |
| --- | --- | --- |
| `cmd/internal/compose/config/operation.go` | 172 | the rule of "Input Rules" |
| `cmd/internal/compose/config/usage.go` | 123 | `batch query key:` |
| `cmd/internal/compose/config/effective.go` | 231 to 232 | value quoted, then a colon and the reason |
| `cmd/internal/compose/config/internal/duration.go` | 18 to 22, 94 | one sentinel for the reason, used three times |
| `cmd/internal/compose/config/operation_test.go` | 129, 132, 167 | plain text (`--x`, `-x`, `-y` are no flags) |
| `cmd/internal/compose/config/operation_test.go` | 248, 249 | `batch query key:` |
| `cmd/internal/compose/config/effective_test.go` | 309, 314 | new environment and file texts; 304 stays |
| `cmd/internal/compose/config/internal/duration_internal_test.go` | 79 | new file text |
| `test/e2e/about_test.go` | 179, 186 | new environment and file texts; 173 stays |
| `test/e2e/cligroup_test.go` | 159, 172, 281 | `helpKey = "batch query key: "` and the two comments |
| `test/e2e/webhooks_test.go` | 335 | plain text: `webhooks get` has no `--limit` |

- The other flag-order assertions use a query flag of their operation in a single run (checked with
  `ff3 help` on the branch build) and stay: `accounts_test.go` 278 (`accounts get --date`),
  `bills_test.go` 451 (`bills get` and `subscriptions get --start`), `object-groups_test.go` 384
  (`list-bill --limit`), `recurrences_test.go` 355 (`trigger --date`), `rule-groups_test.go` 458
  (`list-rule --limit`). `accounts_test.go` 469 (`accounts update <id> --batch`) changes in 1.4.27 (below).
- `duration_internal_test.go` `TestMissesUnit` (lines 21 to 27) asserts no text and stays; it gains the cases of
  section 9.
- New unit cases in `operation_test.go`: a global flag after an argument (`--timeout`, `--timeout=5s`), `-h`, `-5`,
  `--` after an argument, `--=x` (plain), and in batch mode a query flag and `--batch` after the inputs (plain),
  `--help` after the inputs (hint).
- New unit test in `cmd/internal/compose/firefly_golden_test.go`: the guard against global flag names (above).
- New e2e cases: `accounts get <id> --timeout 5s` (global text) and `accounts list --batch <file> --page 2` (plain
  text); `1m30` for each duration source in `about_test.go`.

`--batch` after an argument (1.4.27): always the plain text, for example
`error: usage error: accounts update: unexpected argument "--batch", see 'ff3 help accounts update'`
(before: `...; flags go before arguments, see ...`). Changes, each in the commit that introduced what it corrects:

- Code: `misplacedFlag` checks only `h`, `help` and the query flags of the spec instead of the flag set, so
  `--batch` falls into the plain case without an exclusion. Commit `feat: explain that flags go before
  arguments`.
- Unit, `cmd/internal/compose/config/operation_test.go`, same commit: in the table "an argument with a dash gets
  the hint that is true for it", the rows `{in} --batch` and `{--batch in} --batch` expect the plain text.
- e2e, commit `test(e2e): cover the usage hints and envelope keys`: `test/e2e/accounts_test.go` 482 to 484 on
  `feat/print-fields` (469 on `feat/usage-hints`), `accounts update <id> --batch`, expects the plain text, and the
  test name loses "with a hint at the order".
- Commit `feat: print the body fields of an operation`: a unit row `accounts update 42 --batch --print-fields`,
  plain (the fourth row of the `--print-fields` table).

### Flag Values in Usage Errors (1.4.28)

`accounts get 42 --token=SECRET` printed the token on stderr, in v0.1.0 (then as `firefly`) and in every hint
variant since; `--url=` with a password in it likewise. Rule:

- A usage error that quotes a command-line argument shows an argument that starts with `-` only up to and including
  its first `=`. Other arguments are shown as they are.
- It applies to the two messages that quote an argument: `unexpected argument "<arg>"` (plain text, order hint,
  global hint; in a single run and in batch mode, also after `--`) and `unknown command "<group> <verb>"` (the
  verb, also via `ff3 help`). After `--` the same cut applies: it is one rule in the formatting, and a literal
  `-a=b` is still recognisable as `-a=`.
- Implementation: one function in `internal/cli`, which the `cli` and `config` packages already share, used by
  `UnknownVerbError`, the unknown-command error of `Run` and every `unexpected argument` text of `LoadOperation`.
- Bad flag syntax (1.4.29): the flag package rejects `---token=SECRET` and `--=SECRET` with `bad flag syntax:` and
  the whole argument, before the command (`ff3 ---token=SECRET accounts get 42`) and before the arguments
  (`ff3 accounts get ---token=SECRET 42`). The CLI words this error itself:
  - the shared `parse` in `cmd/internal/compose/config/effective.go`, used for the global flags, the `version`
    flags and the operation flags, works after a failed parse. The flag package takes an argument off its list
    before it reports any problem except bad syntax. So if the parse fails, leaves arguments, and everything
    before the first remaining argument parses again without an error, that argument has the bad syntax;
  - it is then reported as `invalid flag: bad flag syntax: <arg>`, with the argument cut by the same function.
    It is found by the argument, never by cutting the flag package's finished text at `=`. Every other parse
    error, the help request (`-h`, `-help`) and an undefined flag before it keep the flag package's answer, so the
    order of errors is the flag package's own.
  - Texts: `error: load configuration: invalid flag: bad flag syntax: ---token=` before the command,
    `error: invalid flag: bad flag syntax: ---token=` before the arguments.

Texts (exit 2):

```text
$ ff3 accounts get 42 --token=SECRET
error: usage error: accounts get: unexpected argument "--token=", see 'ff3 help accounts get'
$ ff3 accounts get 42 --url=http://u:PASS@host
error: usage error: accounts get: unexpected argument "--url=", see 'ff3 help accounts get'
$ ff3 accounts --token=SECRET get 42
error: usage error: unknown command "accounts --token=", see 'ff3 help accounts'
$ ff3 help --token=SECRET
error: usage error: unknown command "--token=", see 'ff3 help'
```

- With the usage hints (`feat/usage-hints`), the same cut: `unexpected argument "--token="; global flags go before
  the command, see 'ff3 help'`, and `unexpected argument "-limit="; flags go before arguments, see ...`.
- Checked with the binaries of `fix/strict-input-and-answers` and `feat/print-fields` (1.4.28); nothing else prints
  a token or a password of the url:
  - a wrong flag before the command or the verb (`--tokn=`, `accounts get --token=X 42`): the flag package names
    only the flag in `flag provided but not defined`; its `bad flag syntax` error names the whole argument and is
    worded by the CLI (above, 1.4.29);
  - `-token=` after the arguments: covered by the rule;
  - a repeated `--token`: the last one counts, no message;
  - an invalid url (`[::1`, `ftp:`, a query): the messages name the problem, not the url (1.4.15); the url flag is
    a string, so there is no `invalid value ... for flag -url`;
  - a token with a line break: `token contains a line break or another invalid character`;
  - `FIREFLY_TOKEN`, `FIREFLY_URL` and the config file (valid, invalid url, a list as token, an unknown key): no
    value in any message;
  - the debug log, text and JSON, single run and batch: only `msg="run command" command=<group>`; transport errors
    name the method and the path template, not the host.
- Left as they are, because the user put the value there on purpose: the name of an input file in `open input:`
  (also after `--`), an invalid value of a query flag (`--type: invalid value "..."`), an unknown command word
  without a dash, and an invalid `FIREFLY_TIMEOUT`, which shows the duration.
- An unexpected argument without a dash is printed in full, also with an `=` in it:
  `ff3 accounts get 42 token=SECRET` gives `unexpected argument "token=SECRET"`. A file name may contain `=`,
  so cutting there would hide which input is meant.

Commits on `fix/strict-input-and-answers`, before `feat/usage-hints`, which builds on it:

- `test(e2e): keep flag values out of usage errors`: the four command lines above, and two more, each asserting
  the exact text and that stderr does not contain `SECRET` or `PASS`:
  - `ff3 accounts list --batch in.ndjson --token=SECRET`:
    `error: usage error: accounts list: unexpected argument "--token=", see 'ff3 help accounts list'`
    (with the usage hints: `...; global flags go before the command, see 'ff3 help'`);
  - `ff3 -- --token=SECRET`: `error: usage error: unknown command "--token=", see 'ff3 help'` (the
    unknown-command error of `Run`);
  - 1.4.29: `ff3 ---token=SECRET accounts get 42` and `ff3 accounts get ---token=SECRET 42`, with the texts
    of "Bad flag syntax" above.
- `fix: keep flag values out of usage errors`: the function and its unit test in `internal/cli` (`--token=a`,
  `-token=a`, `--=x`, `--x`, `-5`, `-`, `a=b`, `--a=b=c`); a case in `cli_test.go` for both unknown-command
  errors; a case `accounts get 42 --token=a` in `cmd/internal/compose/config/operation_test.go`, plain.
  1.4.29: the check in `parse`, with unit cases in `effective_test.go` (global `---token=a`, `--=a`; a value that
  looks like bad syntax, `--config ---x`, is no flag and is not reported; `--bogus ---token=a` and
  `-h ---token=a` keep the flag package's answer to the first argument) and in `operation_test.go`
  (`accounts get ---token=a 42`, and `---token=a` after `--` is an argument, not a flag).

On `feat/usage-hints`, folded into `feat: explain that flags go before arguments`: the table "an argument with a
dash gets the hint that is true for it" in `operation_test.go` gets an expected argument column, because it builds
the text from the argument; the rows `-limit=2`, `--timeout=5s` and `--=x` then expect `-limit=`, `--timeout=` and
`--=`. In `test/e2e/cli_test.go` (11cbc8b, `test(e2e): cover the usage hints and batch query keys`) three
lines change, because `--token=` and `--url=` after the arguments get the global hint there:

- `accounts list --batch in.ndjson --token=SECRET`:
  `accounts list: unexpected argument "--token="; global flags go before the command, see 'ff3 help'`;
- `accounts get 42 --token=SECRET`:
  `accounts get: unexpected argument "--token="; global flags go before the command, see 'ff3 help'`;
- `accounts get 42 --url=http://u:PASS@host`:
  `accounts get: unexpected argument "--url="; global flags go before the command, see 'ff3 help'`.

### Batch Mode

- Preflight, before reading any input:
  - `svc.Check()`: missing or invalid `url` or `token` is a configuration error, exit 2, no output.
  - `--batch` for an operation with a binary body, or whose results include binary but not JSON (download, the 10
    exports), is a usage error, exit 2.
- Input: every non-empty line of every input (stdin by default, files and `-`) is one envelope
  `{"path": {...}, "query": {...}, "body": <JSON>}`; all three keys are optional.
  - `path` and `query` use the API parameter names (`id`, `accounts[]`). Values are strings, numbers or booleans;
    `query` values may also be arrays of them.
  - An empty array is an invalid line (1.4.15), on reads and writes alike, because it would silently drop a filter:
    `query accounts[]: empty list; leave the key out to send no filter`.
  - Numbers keep their literal text (`1.0` stays `1.0`, `1e3` stays `1e3`, decoded with `json.Decoder.UseNumber`);
    booleans become `true` or `false`.
  - A duplicate key of the envelope, of `path` or of `query` is an invalid line (1.4.15). Reasons:
    `duplicate envelope key query`, `duplicate envelope keys path, query`, `duplicate path parameter id`,
    `duplicate query parameter page`, `duplicate query parameters limit, page`.
  - A duplicate key inside `body` is an invalid line too (E8, decided in 1.4.16), with the body reason of
    section 5: `{"input":"-","line":2,"result":"invalid","kind":"invalid-request","error":"duplicate fields:
    name"}`. The other lines are still sent.
  - An empty value is an invalid line (1.4.15), for every type and for every item of a list:
    `query start: empty value; leave it out to send no filter`, and for a required parameter
    `query start: empty value`. On the command line the same holds for flags, exit 2:
    `error: usage error: accounts list: --date: empty value; leave it out to send no filter`.
  - A value of only whitespace (spaces, tabs, newlines and other Unicode white space, as `strings.TrimSpace` strips
    it) counts as empty and gets the same messages (1.4.19). Firefly III trims strings and turns empty ones into
    null (`TrimStrings`, `ConvertEmptyStringsToNull`), so it would silently drop the filter. A value with
    whitespace around text is sent as written for a parameter without fixed values (`--query " rent "`); for an
    enum it fails the local check (`--type: invalid value " asset ", expected one of ...`, exit 2).
  - Inputs are streamed through `cli.ForEachInput` without `WithMaxBytes`; there is no batch size limit. A single
    line is limited to 10 MiB; a longer line fails, and reading continues after its newline.
- Strict check per line (decided, R3-1): each line is checked when it is read, with the same rules as a single run
  (envelope keys, parameter names, binding, strict body): the handler calls `svc.Validate` for the line, and
  `svc.Call` only if that passes.
  - A failing line is not sent and is reported `invalid`.
  - The other lines are still sent.
  - The process exits 1 if any line is not `ok`.
  - Lines before a failing one may already have been sent; the batch is not validated as a whole.
- Processing: one request at a time, in input order.
- Output: one compact JSON line per processed input line:

```json
{"input":"-","line":1,"result":"ok","kind":"json","body":{"data":{"type":"accounts","id":"42"}}}
{"input":"-","line":2,"result":"ok","kind":"empty","body":null}
{"input":"-","line":3,"result":"failed","kind":"rejected","error":"...","fields":{"name":["...taken."]}}
{"input":"-","line":4,"result":"failed","kind":"not-found","error":"Resource not found."}
{"input":"-","line":5,"result":"invalid","kind":"invalid-request","error":"unknown fields: nmae"}
{"input":"-","line":6,"result":"unknown","kind":"transport","error":"post ...: context deadline exceeded"}
```

| `result` | Meaning | Sent? |
| --- | --- | --- |
| `ok` | the server accepted it | yes |
| `failed` | the server answered with an error | yes; see below for whether it was applied |
| `invalid` | the line failed locally | no |
| `unknown` | transport error, timeout or cancellation after sending started | maybe; check before resending |

- `kind`, present on every line:
  - `ok`: the result kind, `json`, `binary` or `empty` (R4-5);
  - `failed`: `unauthorized`, `forbidden`, `not-found`, `rejected`, `redirected`, `server`, `unexpected`;
  - `invalid`: `invalid-request`;
  - `unknown`: `transport`.
- Whether a `failed` request was applied (R4-3): for `rejected`, `unauthorized`, `forbidden`, `not-found` and
  `redirected` it was not. For `server` and `unexpected` (a 5xx after a partial write, a 409 or 429) it may have
  been applied, so check before resending.
- `error`, absent for `ok` (R4-6):
  - `failed`: the server's `message` text, or, when the answer has none, the stderr form of the kind
    (`unauthorized`, `forbidden`, `not found`, `rejected`, `redirected`, `server error`, `unexpected response`;
    1.4.12, as implemented), while `kind` keeps the hyphenated form (`not-found`);
  - `invalid`: the `Reason` of the invalid request, without the `invalid request:` prefix and without an input
    name, because the line already carries `input` and `line` (for example `unknown fields: nmae`);
  - `unknown`: the wrapped transport error, the same text a single run prints after `error: transport:`.
- `fields` appears for `rejected` only: the field errors of the server's answer.
- A JSON answer whose body does not parse (1.4.30, as implemented): the line is `result: "ok"`, kind `json`,
  `body: null` and `error: "response body is not valid JSON, not shown"`, and it counts as failed for the exit code,
  because `body` must hold JSON. A single run fails too since 1.4.33 (section 7 "Answers That Do Not Parse").
- `body` appears for `ok` only. It holds parsed JSON for kind `json`, a JSON string of the raw bytes for kind
  `binary` (for example the form-encoded answer of `getConfiguration`; read fully, at most 10 MiB), and `null` for
  kind `empty`. Bytes that are not valid UTF-8 are replaced in that string (1.4.15), so binary output belongs in
  single runs.
- Oversized successful body (reservation 3): the request was applied, so the line is not `invalid` and the cause is
  not a usage error. A JSON body over 64 MiB or a binary body over 10 MiB gives `result: "ok"` with its `kind`,
  `body: null` and `error: "response body larger than <limit>, not shown"`. Such a line counts as failed for the
  exit code (exit 1), because the output is incomplete.
- No HTTP status appears in a batch line (C6).
- Error policy: after a failed line, continue with the next one; exit 1 if any line is not `ok` or carries an
  `error`.
- Cancellation (SIGINT): the context aborts the request in flight; its line is reported as `unknown` (or `invalid`
  if it was not sent yet). The remaining lines are not read and produce no output. Exit 1.
- An interrupted batch always exits 1 (1.4.15), also when the signal arrives while the CLI waits for input and the
  input then ends. The error line is `error: batch interrupted: the remaining input was not read`, instead of
  `error: batch failed: at least one line is not ok, see the output`. "Interrupted" wins over "failed", also
  when the last line was in flight.
- Waiting for stdin (1.4.12, accepted as implemented): a read of stdin that blocks is not interrupted by the first
  Ctrl-C, because a blocked `os.Stdin` read cannot be canceled. Stdin is never an interactive terminal here (the
  terminal guard rejects that), so this only happens with a slow pipe. The template's second Ctrl-C terminates the
  process, because the main restores the default signal handling after the first.

## 8. Errors and Exit Codes

Rules:

- Exit code 2 guarantees that no request was sent.
- Exit code 1 does not imply that a request was sent: an input file that cannot be opened or is too large fails
  before the first request with exit 1, as the template defines for file errors. Scripts that need to know use batch
  mode, whose `result` field says it per line.

```mermaid
graph LR
    A[adapter: outcome.go] -->|FireflyResult: JSON, binary, empty| H[handler]
    A -->|ErrInvalidRequest, ErrNotConfigured| H
    A -->|"*ResponseError: ErrUnauthorized ... ErrUnexpected"| H
    A -->|ErrTransport| H
    H -->|"wrapped: apperror.ErrUsage, ErrConfig"| M[main: exitcode.Of]
    H -->|other errors unchanged| M
```

How the adapter maps an HTTP response (`outcome.go`, hand-written and unit-tested):

| HTTP response | Port outcome |
| --- | --- |
| 2xx with `application/json` or a `+json` content type and a body | `FireflyResult{Kind: JSON}` |
| 2xx with a content type the operation declares as non-JSON, and a body | `FireflyResult{Kind: Binary}` |
| 2xx without a content type, with a body that parses as JSON | `FireflyResult{Kind: JSON}` |
| 2xx without a content type, with a body larger than the JSON limit (64 MiB) | the "response too large" error |
| any other 2xx with a body (a web page, an undeclared type, no type, no JSON) | `ErrUnexpected`, `UnexpectedFormat` |
| 204, or 2xx without a body | `FireflyResult{Kind: Empty}` |
| 3xx (redirects are not followed) | `ErrRedirected` |
| 400 or 422 | `ErrRejected`, with `Message` and `Fields` |
| 401 | `ErrUnauthorized` |
| 403 | `ErrForbidden` |
| 404 | `ErrNotFound` |
| 5xx | `ErrServer` |
| any other status (405, 409, 429, ...) | `ErrUnexpected` |
| no response (dial, TLS, timeout, reset, cancel) | `ErrTransport` |
| the generated client fails to build the request | `ErrTransport` |

A request-building error of the generated client (1.4.13) counts as `ErrTransport`, so a batch line reports
`unknown` ("maybe sent") although nothing was sent. This is conservative: such errors cannot occur after the
binding has passed, and treating an unknown case as possibly sent is the safe side.

API errors are values of type `*port.ResponseError`, with the fields `Kind error`, `Message string`,
`Fields map[string][]string`, `Unauthenticated bool` and `UnexpectedFormat bool`. They match their sentinel with
`errors.Is`; `Fields` is set for rejections only, `Unauthenticated` only for `ErrUnauthorized` (1.4.14), and
`UnexpectedFormat` only for `ErrUnexpected` (1.4.18).

| Condition | Detected in | Error class | Exit |
| --- | --- | --- | --- |
| success; batch with all lines `ok` | | nil | 0 |
| unknown group or verb, unknown flag, missing path argument | config, dispatcher | `ErrUsage`, `ErrInvalidFlag` | 2 |
| extra arguments, stdin is a terminal, unsupported `--batch` | handler, `cli` | `ErrUsage` | 2 |
| invalid `FIREFLY_TIMEOUT`, unreadable config file | config | `ErrConfig` and below | 2 |
| `url` or `token` empty, `url` not http or https | adapter: `port.ErrNotConfigured` | `ErrConfig` | 2 |
| `url` with a query or fragment; negative `--timeout` | adapter, `Check` (1.4.15) | `ErrConfig` | 2 |
| an upload input that is a directory | handler, before sending (1.4.15) | none, like an unreadable file | 1 |
| a 2xx answer in a format the operation does not return | adapter (1.4.16, 1.4.17) | none | 1 |
| a parameter or JSON input fails its check, single run | `Validate`: `port.ErrInvalidRequest` | `ErrUsage` | 2 |
| input file cannot be opened, input too large | `cli.ForEachInput` | none | 1 |
| any API error of the table above | adapter: `*port.ResponseError` | none | 1 |
| transport error, timeout, cancellation | adapter: `port.ErrTransport` | none | 1 |
| successful response with a JSON body over 64 MiB | handler | none | 1 |
| successful response with a JSON body that does not parse, single run (1.4.33) | handler | none | 1 |
| batch with at least one line not `ok` (including `invalid` lines) | handler: `errBatchFailed` | none | 1 |

The directory case reads: `error: read <input>: read input: read <input>: is a directory`.

`handler/firefly_errors.go` maps the domain errors to the stderr message and the batch `kind`, and adds the
`apperror` class with `%w`. `internal/apperror` and `cmd/internal/exitcode` need no change.

## 9. Settings

| Flag | Environment variable | YAML key | Default | Description |
| --- | --- | --- | --- | --- |
| `--config` | `FIREFLY_CONFIG` | | none | path of the YAML config file |
| `--log-level` | `FIREFLY_LOG_LEVEL` | `log-level` | `info` | `debug`, `info`, `warn`, `error` |
| `--log-format` | `FIREFLY_LOG_FORMAT` | `log-format` | `text` | `json` or `text` |
| `--url` | `FIREFLY_URL` | `url` | none | base URL; requests go to `<url>/api/v1/...` |
| `--token` | `FIREFLY_TOKEN` | `token` | none | personal access token (Bearer) |
| `--timeout` | `FIREFLY_TIMEOUT` | `timeout` | `30s` | connect, TLS, response-header and idle-read limit |
| `--short` (`version`) | `FIREFLY_VERSION_SHORT` | `version.short` | `false` | print the version only |

- `url`, `token` and `timeout` are global settings of the binary. They follow "Adding a Setting" in
  `docs/development.md` (eight places, `FIREFLY_<FLAG>` naming checked by `settings_test.go`); compose maps them
  onto `firefly.Options`.
- Timeout values (1.4.15): a negative `--timeout` is a configuration error (exit 2); `0` means no limit. Message
  (1.4.15): `error: invalid configuration: firefly not configured: timeout is negative; set
  FIREFLY_TIMEOUT or --timeout (0 for no limit)`.
- A `url` with a query or a fragment is a configuration error (exit 2). The message names the problem and does not
  repeat the url, which could hold credentials: `error: invalid configuration: firefly not configured: url contains
  a query or a fragment; set FIREFLY_URL or --url without it`.
- Durations without a unit (1.4.16, worded in 1.4.23): every duration setting (today only `timeout`) gets the same
  reason, `missing unit; give a unit, for example 30s or 2m`, from the flag, the environment variable and the
  config file alike, exit 2. Texts: "Usage Hint Texts" in section 7.
  - It applies to every value that `time.ParseDuration` refuses only for its last number, so `5` and `1m30` alike.
    1.4.16's `has no unit` was false for `1m30`, which has a unit, only not on its last number. `missing unit` is
    true for both and is the wording of `time.ParseDuration` itself (`missing unit in duration`).
  - How it is recognised (1.4.24), without reading an error text: `time.ParseDuration(v)` fails, `v` ends in a
    digit or a `.`, and `time.ParseDuration(v + "s")` succeeds. This is what `MissesUnit` of 2f094c5 does. The
    middle condition is needed: without it `1u`, `5n`, `5µ` and `1m30u` would count as missing a unit, since
    `us`, `ns` and `µs` are units. Checked with Go:

    | Value | Hint |
    | --- | --- |
    | `5`, `1m30`, `5.5`, `-5`, `+5`, `1m30.5` | yes |
    | `abc`, `5x`, empty, `1u`, `5n`, `.`, `-` | no; the texts for other invalid durations, unchanged |
    | `0` | no, it parses: no limit |

    `-5` gets the hint; with a unit it then fails as negative, which is the next true message.
  - One wording for all three sources: the flag package writes `invalid value "<value>" for flag -timeout`, a
    colon and then the reason, and allows no other form, so the reason is the shared part. The environment and the
    config file write the value quoted, like the flag package, then a colon and the reason.
  - A YAML alias (`token: &d 5` and `timeout: *d`) is not checked for the hint: the value is an alias node, not a
    scalar. It is still refused, with yaml's own text (`invalid value: line 1: cannot unmarshal !!int ...`) and
    exit 2, so nothing goes through silently; an alias to `0` is refused too, although a bare `0` is accepted.
    Checked on `feat/usage-hints` (1.4.23). Left as it is: an alias in a six-key file is unlikely, and the text is
    not misleading.
  - A bare `0` is accepted as zero, no limit, from the flag, the environment variable and the config file alike
    (1.4.17): `--timeout 0`, `FIREFLY_TIMEOUT=0` and `timeout: 0`. Today the config file refuses `timeout: 0`,
    because YAML reads it as an integer; `ParseFile` accepts that one integer.
  - Other invalid durations (`abc`) keep the current texts. The change is in `config`: `Define` uses a duration
    flag value of its own, and `parseEnv` and `ParseFile` add the hint for the missing unit. It applies to every
    duration setting of the template.
- Timeout semantics: `--timeout` applies separately to each of:
  - connecting (`net.Dialer.Timeout`);
  - the TLS handshake (`http.Transport.TLSHandshakeTimeout`);
  - the wait for response headers after the request is written (`http.Transport.ResponseHeaderTimeout`);
  - every pause while reading a response body: an idle-read deadline in `api.go`, reset on each successful read.
    It applies to JSON and binary responses alike, so a download that keeps moving is not limited, and a stalled
    one fails.
  - Sending a request body (upload) has no deadline, because `net/http` offers no idle limit for writes; a stalled
    upload needs SIGINT.
- Token handling: the template requires a flag for every setting; `--token` is visible in the process list and the
  shell history, so `docs/reference.md` recommends `FIREFLY_TOKEN` or the config file.
  - No log line contains the `Authorization` header or the token, at any level. The debug lines and what they
    carry:
    - `run command`: the command group;
    - `run operation`: the operation ID and whether it runs in batch mode;
    - `firefly api call`: method, path template, status and duration;
    - `unexpected format of the answer`: only whether the answer is an HTML page (`html=true`), not its content
      type;
    - `read error answer`, `close answer` (adapter) and `close response` (handler): the error, redacted as in
      section 10.
  - A unit test in the adapter runs a request with debug logging and asserts that the token never appears.

## 10. Component Inventory

| Component | Purpose | Requirement | Cost |
| --- | --- | --- | --- |
| `api/firefly-iii/v1.yaml`, `overlay.yaml` | the contract, vendored, plus our additions | R1, R3, C4 | Low |
| `operations.tmpl`, `operations.yaml` | typed binding table, pending list | R1, C1 | Low |
| `adapter/firefly/api.gen.go` | typed models and client | R3 | Low |
| `adapter/firefly/binding.go` | path and query binding for all operations | R3 | Medium |
| `adapter/firefly/body.go` | strict body check, body field names | R4 | Medium |
| `adapter/firefly/outcome.go` | HTTP response to result kind or domain error | C6 | Low |
| `adapter/firefly/api.go` | `New`, `Operations`, `Check`, `Validate`, `Call` | R6, R7, C5 | Low |
| `port/firefly.go` | port types, interface, domain errors | C2, C6 | Low |
| `domain/firefly.go` | `Operations`, `Check`, `Validate`, `Call`, delegating to the port | C2 | Low |
| `handler/firefly_names.go` | naming rules, aliases, overrides, flag names | R1, R2 | Low |
| `handler/firefly_errors.go` | domain error to stderr message, batch kind, exit class | R6 | Low |
| `handler/firefly_*.go` (3 run files) | group commands, single and batch runs | R2, R4, R5, R6 | Medium |
| `cli/operation.go`, help for verbs | data types; `runHelp` and `Usage` change | C2 | Low |
| `config` `LoadOperation`, `CLIUsage` | flag-only parameters, help text | section 6 | Medium |
| e2e harness (committed) | shared instance plus `fresh` instances | R8 | Medium |

- `api.go` (about 170 lines) holds:
  - the HTTP client with the timeouts of section 9, and no redirect following;
  - the `Authorization` and `Accept` headers, and `Content-Type: application/json` on every POST and PUT, with or
    without a body (an upload sends `application/octet-stream`). Without it, 6.7.23 answers a body-less POST
    such as `currencies enable` with 415 "Content-Type header cannot be empty" (checked). One request editor
    registered at client construction sets the headers;
  - the lookup of the binding by operation ID, and response reading;
  - the conversion of `operationMeta` to `port.FireflyOperation` (content types to kinds, path to resource).
  - `Accept` lists the operation's 2xx content types, then `application/json` (for error bodies). A JSON type comes
    first where the operation has one, because Laravel answers unauthenticated requests without a JSON `Accept`
    with a redirect to the login page.
  - For binary operations (download, the 10 exports), `Accept` is exactly `application/json,
    application/octet-stream` (1.4.12, JSON first). Checked on 6.7.23:
    - success: export and download still answer 200 `application/octet-stream` with the bytes;
    - errors: a bad export parameter answers 422 JSON, a wrong token 401 JSON, and an unknown attachment 404 JSON;
    - with octet-stream first (the order until 1.4.11), the same errors gave a 302 to an HTML page or HTML 404;
    - with `application/octet-stream` alone, 406 (1.4.4).
- Secrets in requests (1.4.12): the access token travels only in the `Authorization` header, and the cron token
  is a path argument (`cron get <cliToken>`). No other operation carries a secret in its path or query (checked in
  the spec: `cliToken` is the only such parameter).
  - No complete token from what the server sends, and none from what the program logs, appears in error messages,
    logs or anything else on stderr; the body of a successful answer is not covered (second limit below).
    Exception: a secret typed in the wrong place on the command line is printed as typed, for example
    `accounts get 42 token=SECRET`, `cron get X X`, `cron get --batch X` (the input file name) or `cron X`
    (section 7 "Flag Values in Usage Errors"). Logs and transport errors use the path
    template (`/v1/cron/{cliToken}`), never the real URL. A transport error is built from the cause inside
    `*url.Error`, whose own text holds the full URL: `error: transport: get /v1/cron/{cliToken}: dial tcp ...`.
  - Transport errors are redacted too (1.4.30, cases worded in 1.4.31): `net/http` quotes parts of an answer it
    cannot parse, and these parts can hold a token.
    - A plain echo on the wrong port sends back the request. `net/http` reads its first line as a status line and
      quotes only the status code field, which is the path: `malformed HTTP status code "/api/v1/cron/[cron
      token]"` after redaction. The `Authorization` header is never shown in this case.
    - The access token gets into a transport error only if it stands in a part that `net/http` quotes, for example
      an answer with `Content-Length: <token>` (`bad Content-Length "[token]"` after redaction).
    - The adapter's redactor (`redact.go`) replaces both tokens as written and in the form `%q` writes them, the
      cron token also path-escaped, longest first, with the same masks as for error answers.
    - It covers every transport error of a call, also those while the answer is read or closed (the idle-read
      body), and with them the debug log lines `read error answer` and `close answer`.
    - The redacted error keeps its cause: `errors.Is` and `errors.As` still find it, so the kind stays
      `transport`.
  - `net/http` also logs on its own, through the standard `log` package, when a server sends data after a valid
    answer (`Unsolicited response received on idle HTTP channel starting with ...`), quoting both tokens.
    `cmd/ff3/main.go` discards the output of the standard logger (`log.SetOutput(io.Discard)`) before anything
    else; the program's own logger is `slog` on the injected stderr and does not use it. So that line never
    appears, and every other message through the standard logger is lost too. `RunCLI` called in process, as
    `WireSuite` does, does not have this protection.
  - Known limits, accepted:
    - if the connection breaks off in the middle of an echoed token, the part received so far can appear in the
      error, because only complete tokens are recognised;
    - an HTTP echo service that answers 200 with the request as JSON is a normal answer: stdout shows the access
      token and the cron token in full, the exit code is 0, and a batch puts the same body into its line. The body
      of a successful answer that parses is printed as received (Output Rules), and that contract stays.
  - Tests in `ProcessSuite`, each for the access token and the cron token, in a single run and in a batch:
    `TestTokensInBrokenAnswer` (the plain echo for the cron token, the `Content-Length` answer for the access
    token) and `TestTokensInSurplusAnswer` (surplus data after a valid answer).
  - Error answers are redacted, in case a server or proxy echoes the request: the access token becomes `[token]`,
    and the value of a `cliToken` argument becomes `[cron token]`, also in its URL-escaped form. The redaction runs
    on the decoded texts of the parsed answer (message and field messages), not on the raw bytes, so every
    JSON-escaped way of writing a token is covered (corrected in 1.4.13, as implemented).
  - Longer secrets are replaced first (1.4.14, as implemented), so a cron token that starts with the access token
    becomes `[cron token]` as a whole, instead of `[token]` followed by the rest of the cron token. An empty secret
    never occurs: `Check` rejects an empty token, and the path rule rejects an empty cron token.
  - A token with a line break or another character invalid in a header is a configuration error:
    `error: invalid configuration: firefly not configured: token contains a line break or another invalid
    character`.
- `port/firefly.go` holds:
  - `FireflyAPI{Operations, Check, Validate, Call}` (1.4.9), four methods, within `interfacebloat`'s limit of 5:
    - `Operations() []FireflyOperation`;
    - `Check() error`, which reports missing settings;
    - `Validate(FireflyRequest) error`, which binds the path and query values and checks the body as `Call` would,
      but sends nothing; for a binary body it checks path and query only;
    - `Call(context.Context, FireflyRequest) (FireflyResult, error)`, which validates again (the same hand-written
      `prepare` function in the adapter) and sends.
    - Rejected: a `Prepare`/`Send` pair. It would need an opaque prepared value in the port, either `any` or a
      struct the adapter fills, and it saves only the repeated binding of one request, which is cheap.
      `Validate` adds no type and no HTTP term to the port.
  - `FireflyRequest{OperationID, Args, Query map[string][]string, Body io.Reader}`;
  - `FireflyResult{Kind ResultKind, Body io.ReadCloser}` with `ResultJSON`, `ResultBinary`, `ResultEmpty`. The
    body is streamed (R4-4): the handler copies a binary body to stdout as it arrives and closes it, and reports a
    close error. A JSON body is read fully by the handler, at most 64 MiB, because it adds a trailing newline and
    embeds it in batch lines, and since 1.4.33 because it is checked before it is printed. An empty result has an
    empty body that is safe to close.
  - The adapter returns the body wrapped in the idle-read deadline reader of section 9, and keeps the request
    alive until the handler closes the body: the context of the call is not canceled when `Call` returns, only
    when the body is closed or the caller's context ends (reservation 1). So the idle-read deadline and SIGINT
    cancellation keep applying while the handler reads.
  - Error bodies are read by the adapter itself, at most 1 MiB, to fill `ResponseError`. A longer error body is
    truncated, not an error: the message comes from the first 1 MiB if that parses, otherwise the kind word is
    used;
  - `FireflyOperation{ID, Resource, Summary, Args, Params, Body BodyKind, BodyFields, BodyShape, Results
    []ResultKind}` (`BodyShape` since 1.4.16: the field shape of `--print-fields`, as JSON text) and
    `FireflyParam{Name, Kind, Required, Usage}`;
  - sentinels `ErrInvalidRequest`, `ErrNotConfigured`, `ErrUnknownOperation`, `ErrTransport`, `ErrUnauthorized`,
    `ErrForbidden`, `ErrNotFound`, `ErrRejected`, `ErrRedirected`, `ErrServer`, `ErrUnexpected`;
  - `ResponseError{Kind, Message, Fields, Unauthenticated, UnexpectedFormat}`, which wraps one of the response
    sentinels; `Unauthenticated` is set only for `ErrUnauthorized` (1.4.14), `UnexpectedFormat` only for
    `ErrUnexpected` (1.4.18).
  - No field holds a status number, a content-type string, a method, a URL path or a header.
- `domain/firefly.go` (about 30 lines) has no business logic. It exists because the template's flow is handler to
  domain to port, and the template is binding (C2): ceremony by design.

## 11. Technology Choices

| Choice | Simpler alternative rejected | Why rejected |
| --- | --- | --- |
| oapi-codegen client, raw `*http.Response` | generic `ff3 call GET /v1/...` | not typed; decided against |
| binding table from a user template | hand-written Go per operation | fails `dupl` and `funlen`, measured |
| | reflection over the client plus embedded spec | needs a merge tool; run-time errors |
| | custom generator program | more code than one template |
| `exclude-operation-ids` as pending list | generate all 248 at once | no feature commits |
| rule-based names plus 10 overrides | pure kebab `operationId`; 248 curated names | decided by the user |
| strict check, then send the original bytes | re-encode the typed struct | drops `null` and zero values |
| domain result and errors at the port | HTTP status and content type at the port | decided by the user (C6) |
| sequential batch, continue on error | parallel; stop on first error | YAGNI; resume needed |
| PostgreSQL container per Firefly instance | SQLite inside the container | breaks 3 operations (user decision) |

- Lint measurement: two group tables of identical shape give 2 `dupl` findings; one function with 14 entries of 8
  lines gives `funlen` 114 > 60. `gochecknoglobals` rules out a package-level table. Exclusions are forbidden (C1).
- Reflection with an embedded spec (D'), measured on an Apple M2 Pro:
  - Parsing the spec takes 7 to 12 ms per invocation as JSON (625 KB) and 29 to 39 ms as YAML (820 KB).
  - The JSON variant would need a tool that applies the overlay and converts YAML to JSON at `make generate`. No
    existing tool does both, so it would be a custom generator.
  - Type errors would move from compile time to run time.
  - Rejected for these reasons, not for the start-up time, which would be acceptable as JSON.

## 12. Testing

| Level | Subject | Package |
| --- | --- | --- |
| unit | `LoadOperation`: kinds, positional split, `--batch`, help, unknown flags, ignored env | `compose/config` |
| unit | naming rules, overrides, golden list with flags, completeness | `cmd/internal/compose` |
| unit | `binding.go`, `body.go`, `outcome.go`, `api.go` via a fake transport; generated files | `adapter/firefly` |
| unit | single and batch runs, `Validate` before `Call`, error mapping, against a fake port | `internal/handler` |
| integration | `ProcessSuite`: the race-built binary as a process, against local servers | `cmd/ff3` |
| integration | `WireSuite`: `RunCLI` in process, every request against the spec | `cmd/internal/compose` |
| e2e | CLI image against `fireflyiii/core:version-6.7.23` | `test/e2e` |

- Integration tests (1.4.30) need no Docker; `docs/development.md` "Integration Tests" has the rules for new ones.
  - `ProcessSuite` runs the real program with real pipes, signals and environment. The server misbehaves on
    purpose: it fails, stalls, answers something other than HTTP, breaks off, or has an untrusted certificate. It
    checks settings from the file, the environment and flags in the request that arrives (and that a proxy in the
    environment is not used); batches, uploads and downloads while they run; SIGINT and SIGTERM, closed pipes and
    exit codes; and that no token reaches stderr or the output of a failed run (`TestFailures` checks the access
    token also at debug level). Both sides wait for each other through channels instead of sleeping; only a test
    about a timeout lets time pass.
  - `WireSuite` calls each of the 248 operations with every parameter the spec knows, in a single run and, for the
    operations that have a batch mode, as a batch line, and compares the request with `v1.yaml` plus
    `overlay.yaml`. It reads the two files on its own, sharing no code with the generated client, so it finds what
    the generator, its template or the adapter get wrong. It also covers an upload file that fails to read
    halfway, which a real process cannot produce.
- Compose unit tests use the adapter's descriptors, because handler tests may not import the adapter.
  - Golden list: `testdata/commands.golden` holds every command with path arguments, flags, operation ID, method
    and path (Appendix A); `-update` rewrites it. The test also fails on any duplicate `group verb`.
  - Completeness: every `operationId` of `v1.yaml` and of the overlay actions that add operations (the reading
    rule of section 14) is either in the binding table or in the pending list (`exclude-operation-ids` in
    `operations.yaml`), never in both. The last `feat` commit adds the
    assertion that the pending list is empty; from then on a missing operation fails the build.
- Naming unit tests in the handler: one case per rule of section 7 (including `ss`, `ies` and the plural cases) and
  one per override.
- Adapter tests run every binding entry through a fake transport. They cover:
  - the method, the path with substituted values, and the query encoding of lists;
  - `Authorization` and `Accept`;
  - the strict body check: every unknown field reported, nested paths, a wrong JSON type, two JSON values in one
    input, `required` not enforced;
  - `outcome.go`: one case per row of the mapping table in section 8, including a 422 with a Laravel `errors`
    object, a 422 without one, an empty 200, a form-encoded 200 and an HTML 500;
  - the upload body forwarded unchanged, the idle-read timeout, the token redaction, and `generated_test.go`;
  - streaming (reservation 2): the returned body is wrapped by the idle-read deadline and stalls fail; the request
    context stays alive until `Close`; an error body over 1 MiB is truncated and still yields its kind.
- Validate before send (1.4.9):
  - The fake port records the order of `Validate` and `Call` and fails the test if any `Call` comes before the last
    `Validate` of a single run.
  - `accounts store valid.json invalid.json` gives exit 2 with no `Call`.
  - A batch with valid, invalid, valid gives `Validate` for each line and `Call` for the two valid ones.
  - An upload calls `Validate` without reading the body, and the body is read once, by `Call`.
  - Adapter tests check that `Validate` and `Call` give the same result for the same request.
- Handler tests: the input convention, the terminal guard, "check all inputs before sending" in single runs, "check
  per line" in batch runs, the output rules, the batch line format (`result`, `kind`, `fields`, no status), the
  preflight, cancellation, every domain error's stderr message (including the `check FIREFLY_TOKEN` hint for
  `ErrUnauthorized`), and the exit classes.
- Handler streaming cases (reservation 2): a binary body is copied to stdout and closed; a close error is reported;
  a JSON body over 64 MiB in a single run prints nothing on stdout, reports the oversized body on stderr and exits
  1; a batch binary body over 10 MiB gives the oversized-body line of section 7 and exit 1.
- Broken JSON answers (1.4.33): handler unit tests cover the cases of section 7 "Answers That Do Not Parse", and
  `ProcessSuite` covers the exit code, both streams and the absence of the token. There is no e2e test, because
  Firefly III does not send broken JSON; the e2e run shows that no working operation is refused.
- Generated code: compiled, checked by the regenerate diff in CI, structure-checked by `generated_test.go`, and
  exercised by the adapter tests; `*.gen.go` stays out of the coverage figure (E4, accepted).

### e2e Contract

Source of truth: the committed harness, commit "test(e2e): run against a firefly iii container" (with its fixups
squashed in) and commit "fix: stop e2e-test from rebuilding the images". Files: `test/e2e/firefly/firefly.sh`,
`personal-access.php`, `routes.php`, `test/e2e/firefly_test.go`, and `E2E_FIREFLY_IMAGE` in the Makefile.

What the harness provides:

- Image `fireflyiii/core:version-6.7.23` pinned by digest, `APP_ENV=testing` (no result cache), mail to the log, a
  test network with the cleanup label.
- Database (user decision, 1.4.2): one PostgreSQL container per Firefly instance, shared and `fresh` alike, named
  `<name>-db` after its instance and removed with it.
  - Image: `E2E_POSTGRES_IMAGE`, `postgres:18.7-alpine` pinned by digest. Like `E2E_FIREFLY_IMAGE`, it is defined
    once in the Makefile, exported by `make e2e-test` and passed on by `make firefly-up`.
  - It runs on a tmpfs with `fsync` off; the data lives only as long as the test instance.
  - Reason: on SQLite, Firefly 6.7.23 stores exchange-rate dates as `Y-m-d H:i:s` and looks them up as `Y-m-d`,
    so `exchange-rates get-on-date`, `update-on-date` and `delete-on-date` fail with 404 or 500.
  - On PostgreSQL all three answer as specified (checked: 200, 200, 204).
  - The harness has this change; the image variable and the `<name>-db` container are described above.
- One user, the owner `e2e@example.com`, with a personal access token, created through `docker exec` without
  interaction:
  - `php artisan system:create-first-user <email>`;
  - `php artisan passport:client --personal`;
  - `personal-access.php` piped into `php` (`$user->createToken(...)`);
  - a check against `/api/v1/about`.
  The owner's token is the only credential of an instance.
- `STATIC_CRON_TOKEN` on every instance. The `firefly` struct holds it as `cronToken`, and `firefly.sh up` prints
  `export FIREFLY_CRON_TOKEN=...`. `GET /v1/cron/<token>` answers 200 on a fresh instance.
- `firefly.sh routes [--name]` (`routes.php`) prints the 248 sorted `METHOD /v1/path` lines; the Go helper is
  `(f *firefly) routes(t)`, and `TestRoutes` is a smoke check.
- `env.shared`: one instance shared by all suites of a run.
- `env.fresh(t)`: a new instance for the calling test, removed when the test ends.
- The CLI image runs on the test network with `FIREFLY_URL` and `FIREFLY_TOKEN` from `cliEnv()`; stdin goes through
  `docker run -i`, and stdout, stderr and the exit code are read separately.

The full route comparison against spec plus overlay is the drift test `TestFirefly/spec-routes`, committed in
step 2 and passing from the generated-client commit on (section 12 "Drift Tests").

Suite naming convention (R3-5):

- One file per group: `test/e2e/<group>_test.go`, with a testify suite `<Group>Suite`.
- `TestFirefly` runs it as the subtest `TestFirefly/<group>`, where `<group>` is the exact group name of section 7
  (`accounts`, `budget-limits`), next to the existing `TestFirefly/Setup`.
- Per-commit runs select groups with an anchored regex per level, so `budgets` does not also match `budget-limits`:
  `go test -tags e2e -count=1 -run '^TestFirefly$/^(Setup|accounts|budgets)$' ./test/e2e/`.

Isolation rules for test authors:

- Every object a test creates has a unique name (`randomSuffix()`). A test asserts only on objects it created: look
  them up by the returned id, filter lists and check that the created id is contained. Never assert list sizes,
  totals, sums or "the first element".
- Insight, chart and summary tests query only the test's own accounts (`--accounts`) and a date range no other
  test uses, or assert the JSON shape and the exit code only.
- `chart get-account-overview` on the shared instance is always called with `--preselected` or `--accounts`
  (1.4.9). With neither, the server uses the preference `frontpageAccounts` and creates it on the first call, which
  changes the shared instance for every later test. Checked live: the preference does not exist before the calls,
  is still absent after a call with `accounts[]` only, and exists after a call with neither filter. The behaviour
  is known for `get-account-overview` only.
- Tests do not depend on each other or on their order.
- `recurrences trigger` runs on the shared instance against the test's own recurrence (1.4.6). It creates a
  transaction dated today on the recurrence's own accounts. That is acceptable: insight, chart and summary tests
  query only their own accounts, and no test asserts totals.
- The owner (the token's user) is never updated, disabled or deleted by any test. `users` tests create a second
  user with `users store`, then get, update and delete that user; this is safe on the shared instance.
- Operations on seeded or shared objects run on the shared instance only against objects the test created itself:
  - its own currency code (`currencies store` with a random code) for `currencies enable`, `disable`, `update` and
    `delete`;
  - its own link type for `link-types update` and `delete`;
  - its own currency pair (two own currencies) for every `exchange-rates` write: `store`, `store-by-date`,
    `store-by-pair`, `update`, `update-on-date`, `delete`, `delete-pair` and `delete-on-date` (R3-4).
  Tests that need a seeded object (for example disabling `EUR`) use `fresh`.
- Operations that change global state use `env.fresh(t)`, one instance per test function:
  - `currencies set-primary`;
  - `configuration set`;
  - `preferences store` and `preferences update`;
  - `user-groups update`;
  - `cron get`;
  - `rules fire` and `rule-groups fire`;
  - `batch finish`;
  - `data bulk-update-transactions`;
  - `data destroy` and `data purge`.
  Subtests inside one such test share its instance in written order. Because the owner is never touched, any order
  works, and `data destroy` and `data purge` can run at the end of their own test without affecting anyone.
- Bodies are written the way the server needs them, not the way the spec types them. Section 14 lists the known
  differences; for `piggy-banks store` the overlay fix is needed before the feature works.

How objects without a direct `store` come into existence (R3-6):

- `available-budgets get` and `list`: there is no API to create one. The tests require their fixture: they create
  what makes the server produce an available budget and fail when none exists (1.4.15; the not-found fallback is
  gone).
- `object-groups get`, `update`, `delete`, `list-bill`, `list-piggy-bank`: the group comes from
  `object_group_title` on `piggy-banks store` or `bills store`, and is found by its unique title in
  `object-groups list`.
- `transaction-journals get-transaction`, `list-links`, `delete`: the journal comes from `transactions store`
  (`transaction_journal_id` of the first split).
- `piggy-banks list-event`: an event comes from changing `current_amount` through `piggy-banks update`. Covered by
  a JSON list with the own event, or an empty list.
- `transactions list-event`: from a transaction stored with `piggy_bank_id` of an own piggy bank. Covered by a JSON
  list, possibly empty.
- `budget-limits list`: from `budgets store-limit` on an own budget; the own limit is contained.
- `webhooks get-messages`, `get-message-attempts` and the single message and attempt operations: the tests require
  their fixture, a delivered message with its attempt (delivery does happen, below), and fail without it (1.4.15;
  the not-found fallback is gone).
- Webhook delivery does happen in the harness (corrected in 1.4.7): synchronously after the triggering response, and
  an active webhook reached `example.com`. Tests therefore create inactive webhooks (`"active": false`), or point
  them at a refused local URL; every delivery attempt then adds a failed attempt to the messages.

What "covered" means, per operation, at minimum: the command exits as documented and prints a JSON body (or the
documented bytes), and the test checks at least one field it can predict. Error cases are asserted on the kind
word and message on stderr (`firefly api: not found`), or on `result` and `kind` in batch lines, never on HTTP
status numbers.

Required for the strict body decision:

- `accounts get 42 | jq '.data.attributes' | accounts update 42` exits 2, sends nothing (the account is unchanged
  afterwards), and stderr names the unknown fields (at least `created_at`).
- `accounts get 42 | jq '.data.attributes | {name, iban, notes, active} | del(..|nulls)' | accounts update 42`
  exits 0, and the change is visible in a following `get`. Verified with curl against 6.7.23 (section 14).
- In batch mode, a file with one valid line, one line with an unknown field and one valid line sends the first and
  third, reports the second as `invalid` with kind `invalid-request`, and exits 1.

Special cases:

- `cron get <token>`: the token comes from `cronToken`. Covered: exit 0 with a JSON body, on `fresh`.
- `release-notes get`: may need internet. Covered: exit 0 with JSON, or exit 1 with one of the API kind words
  (`error: firefly api: <kind>:`), which shows the request reached the server. An `error: transport:` line fails
  the test (R4-2).
- `webhooks submit` and `webhooks trigger-transaction`: exit 0 on the test's own webhook.
- `notifications test <channel>`: exit 0 and nothing on stdout for the `email` channel (the server answers 204,
  kind `empty`); mail goes to the log.
- `currencies list-exchange-rates <code>`: the server fails with an upstream bug (section 14). Covered: exit 1 with
  `error: firefly api: server error:`, which shows the request reached the route. If a later image fixes the bug,
  the test fails and is changed to the normal rule.
- The overlay operations are covered like any other; their e2e tests are the only check that our hand-written
  definitions match the server.

### Drift Tests (Specification for the Test Author, 1.4.10)

Two e2e tests compare the server with the contract. They are committed in step 2 of section 13, with the other e2e
tests, and fail until their inputs exist, like every other e2e test before its feature.

Where they live:

- File: `test/e2e/drift_test.go`, a testify suite `DriftSuite`.
- `TestFirefly` runs it as two subtests of its own, `TestFirefly/spec-routes` and `TestFirefly/spec-params`. They
  are not nested under `Setup`, because the per-commit check selects `^(Setup|<groups>)$`. `spec-routes` joins the
  per-commit check from the generated-client commit on (step 3), and `spec-params` from the plumbing commit on
  (step 4). The prefix `spec-` cannot clash with a group name.
- Both run on the shared instance and change nothing on it.

Inputs:

- The tests run on the host with `go test ./test/e2e/`, not in the CLI container, so they read repository files
  directly, by paths relative to the package directory `test/e2e`:
  - `../../api/firefly-iii/v1.yaml`: the vendored spec;
  - `../../api/firefly-iii/overlay.yaml`: the overlay;
  - `../../cmd/internal/compose/testdata/commands.golden`: the golden command list.
  They parse YAML with `go.yaml.in/yaml/v3`; no depguard rule covers `test/e2e`.
- Server routes: `(f *firefly) routes(t)` (`firefly.sh routes`), one `METHOD /v1/path` per line with the server's
  placeholder names, as today.
- Server parameter keys: a new helper `(f *firefly) params(t)` runs `firefly.sh params --name <instance>`, which
  prints one JSON object per line:
  `{"method":"GET","path":"/v1/accounts/{account}/transactions","action":"<Controller>@<method>","keys":["limit",...]}`.
  `path` has no `/api` prefix and keeps the server's placeholder names; `keys` holds the keys the action and its
  request classes read (section 14, method). Keys are plain parameter names: `params.php` reduces a validation key
  such as `accounts.*` or `accounts.0` to the part before the first `.` (`accounts`), and lists each key once. A
  route whose action method does not exist (`currencies list-exchange-rates`) has no line.
- The PHP script `test/e2e/firefly/params.php` and the `params` subcommand of `firefly.sh` go into the harness
  commit as a `fixup!`, like `routes.php`.
- When an input file is missing, the test fails with one line naming the file and the commit that adds it:
  `api/firefly-iii/v1.yaml not found; it is added in the generated-client commit`, the same for
  `api/firefly-iii/overlay.yaml` (both arrive in step 3), and `cmd/internal/compose/testdata/commands.golden not
  found; it is added in the CLI plumbing commit` and `api/firefly-iii/operations.yaml not found; it is added in the
  CLI plumbing commit` (both step 4).

Golden line format (`commands.golden`): the header line first, then one command per line, sorted by column 1 in
byte order, columns separated by one tab. This is what the `-update` writer produces:

```text
# command<TAB>flags<TAB>operation id<TAB>method and path<TAB>note
accounts get <id><TAB>--start --end --date<TAB>getAccount<TAB>GET /v1/accounts/{id}<TAB>
currencies set-primary <code><TAB><TAB>primaryCurrency<TAB>POST /v1/currencies/{code}/primary<TAB>override
summary get-basic<TAB>--start --end --code<TAB>getBasicSummary<TAB>GET /v1/summary/basic<TAB>
```

Scope (1.4.11): `commands.golden` is written from the adapter's binding table, which leaves out the operations of
the pending list (`exclude-operation-ids` in `api/firefly-iii/operations.yaml`). So the golden file and
`spec-params` cover enabled operations only. At the plumbing commit (step 4) the file holds only the header; it
grows with each `feat` commit and holds all 248 commands after the last one. Appendix A lists all 248 from the
start.

- Column 1: `<group> <verb>` and the path arguments as `<name>` in path order.
- Column 2: the query flags in help order, separated by one space, without `--batch` and `--print-fields`; empty
  for none.
- Column 3: the operation ID.
- Column 4: method and spec path (after the overlay), with the spec's placeholder names, without `/api`.
- Column 5: `override`, `overlay`, `override,overlay` or empty. Trailing empty columns keep their tab.
- The first line is the header comment above; there are no other comment lines.

Matching a golden line or a spec operation to a server route: both sides are normalised as in the route
comparison. Every `{...}` placeholder becomes `{}`, a leading `/api` is dropped, and method and path are compared as
`METHOD path`. `GET /v1/accounts/{id}/transactions` and `GET /v1/accounts/{account}/transactions` both become
`GET /v1/accounts/{}/transactions`.

`spec-routes`:

- Expected set: every method and path of `v1.yaml`, plus the methods of every path entry that an overlay action
  with target exactly `$.paths` adds. Only the five method keys `get`, `put`, `post`, `delete` and `patch` of a path
  item count; other keys such as `parameters`, `summary` or `servers` are skipped. The exclusion list in the test is
  subtracted (empty today; see "Policy for Later Drift" in section 14). The overlay is read by the Overlay Reading
  Rule of section 14.
- Classifier failures: an action at the path-item or operation level, an `update` at exactly `$.paths` whose value
  is not a path map, and any wildcard or filter in the path or method segment (`$.paths[*]...`,
  `$.paths['/x'][*]...`, `$.paths[?...]...`). The only accepted forms there are `$.paths['<path>']` for the path
  and `.get`, `.put`, `.post`, `.delete` or `.patch` for the method.
- A failure reports three sorted lists, each line one route or action: `served, not in spec or overlay: GET
  /v1/x/{}`, `in spec or overlay, not served: ...`, and `overlay action <n> (<target>): <rule broken>`.

`spec-params`:

- For each golden line: find the server line by the normalised method and path. Convert the server keys by the
  flag rule (`[]` dropped, `_` to `-`), and check that every flag of column 2, without its `--`, is among them.
- A flag the server does not read fails the test, unless it is in the known-ignored table below. The table lives
  in the test as data, each entry with its reason.
- A golden line without a server line fails, unless the operation is `listExchangeRatesByCurrency` (no server
  method, section 14).
- Empty golden file: when `commands.golden` holds no command line (step 4, before the first `feat` commit), the
  test calls `t.Skipf("commands.golden lists no enabled operation yet")`. It passes in `go test` but shows as
  skipped, so it does not look like a real check.
- Stale known-ignored entries (final rule, 1.4.11):
  - an entry whose command is in `commands.golden` is stale when that command no longer has the flag, or when the
    server now reads the flag;
  - an entry whose command is absent from `commands.golden` is stale only when the pending list is empty. The test
    reads `exclude-operation-ids` from `../../api/firefly-iii/operations.yaml`. While that list is not empty, an
    absent command is assumed to be pending, and the entry is skipped with a `t.Log` line. Once the last `feat`
    commit empties the list, an absent command means it was removed or renamed, and the entry fails as stale;
  - so the table cannot go stale, and it does not fail while operations are still pending.
- A failure reports one sorted line per finding: `<group> <verb>: --<flag> is not read by <action>`, `<group>
  <verb>: no server route for <METHOD path>`, or `known-ignored entry <group> <verb> --<flag> is stale`.
- The reverse direction (server keys without a flag) is not asserted (section 14).

Known-ignored parameters (copy into the test):

| Command | Flags | Reason |
| --- | --- | --- |
| `exchange-rates get` | `--limit`, `--page` | single object; nothing to page |
| `exchange-rates get-on-date` | `--limit`, `--page` | single object; nothing to page |
| `tags get` | `--limit`, `--page` | single object; nothing to page |
| `search accounts` | `--limit`, `--page` | the server ignores them (section 14, 1.4.7) |
| `rule-groups test` | `--limit` | the server ignores it: one page with `per_page` 31337 (1.4.6) |
| `rule-groups test` | `--search-limit`, `--triggered-limit` | not read by the action (static check, 1.4.8) |

## 13. Commit Plan and Adding Operations

Order, decided by the user:

1. Harness commit "test(e2e): run against a firefly iii container", done, including the cron token and the routes
   subcommand. A `fixup!` adds `test/e2e/firefly/params.php`, the `firefly.sh params` subcommand and the
   `(f *firefly) params(t)` helper (1.4.10).
2. All e2e test commits, one per group (`test(e2e): add <group> tests`), written against Appendix A, the golden file
   and sections 7, 8 and 12. They fail with exit code 2 (unknown command) until their feature exists; that is
   expected. Step 2 also holds `test(e2e): add drift tests` (section 12 "Drift Tests"). It fails until
   `overlay.yaml` (step 3) and `commands.golden` (step 4) exist.
3. Generated client: `v1.yaml`, `overlay.yaml`, `client.yaml`, `api.gen.go`, `generate.go`, the
   `oapi-codegen/runtime` requirement, and the AGENTS.md "Decisions" update for the new modules. From this commit on,
   `TestFirefly/spec-routes` passes and joins the per-commit check. Drift fixes known before the first feature go
   into this commit (R4-7): the 4 added operations
   and every fix of section 14 "Request Schemas", "Responses" and "Server Features Missing from the Spec": the
   `piggy-banks store` fix, the `currencies set-primary` response, `liability_direction` on `AccountUpdate`,
   `batch_submission` on `TransactionStore` and `TransactionUpdate`, the `apply_rules` query parameter of
   `batch finish`, the three values added to `AttachableType`, `page` and `limit` on the 5 paginated lists of
   section 14, the boolean `unused` of `data destroy` (section 5), and the 1.4.8 fixes of section 14 "Query
   Parameter Check" (`code`, `types`, the chart's `accounts[]`, `preselected` without `empty`, and an integer
   `currency_id` in `BudgetLimitStore`). Fixes found later go into the feature commit (step 5).
4. CLI plumbing (`feat: ...`): settings, `LoadOperation`, the `internal/cli` changes, port, domain, `binding.go`,
   `body.go`, `outcome.go`, `api.go`, handler, `operations.tmpl` and `operations.yaml` with every operation in the
   pending list (empty table), unit and integration tests, `commands.golden` (format in section 12 "Drift Tests").
   From this commit on, `TestFirefly/spec-params` passes and joins the per-commit check.
5. One `feat(<group>): ...` commit per group: remove the group's IDs from the pending list, `make generate`, fix
   drift through `overlay.yaml` if an e2e test shows it, run the checks, and commit with the generated files. The
   last one adds the empty-pending assertion. Example: `PiggyBankUpdate` may need the same
   `transaction_currency_id`/`transaction_currency_code` fields as `PiggyBankStore` (not verified); if the
   `piggy-banks update` e2e test shows it, the fix goes into `feat(piggy-banks)`.

Steps 1 to 5 were the first pull request. It is merged and released as v0.1.0, the tree of `9c67cbb`
(`feat(data): export, bulk update, destroy and purge data`), with architecture 1.4.14. Everything below came after
it, checked with `git show v0.1.0:<path>`.

### After v0.1.0 (1.4.16)

Every change after v0.1.0 goes into a pull request of its own, grouped so that each can be reviewed, released and
reverted alone. The same rules hold inside each one: the e2e test commit comes first and fails until the change
exists; the change follows. In this order:

1. Pull request #2, tests that require their fixtures (branch `test/require-fixtures`): the webhook and
   available-budget tests create what they check and fail without it; the not-found fallback is gone (section 12,
   1.4.15).
2. Pull request #3, fixes and their tests (branch `fix/batch-and-input-checks`). It holds the contract consequences
   of code review round 1 (1.4.15) and their wordings (section 7):
   - empty query values and empty lists are refused;
   - the duplicate-key reasons;
   - the interrupted batch;
   - the directory error;
   - the negative timeout and the url check.
3. Documentation (branch `docs/user-guide`): a short README plus pages under `docs/`. `docs/reference.md` holds
   the settings and error messages; `docs/scripting.md` and `docs/known-limits.md` hold the recipes and the
   warnings of section 14 (tags, users) and E7. `docs/maintenance.md` holds the Firefly III upgrade below and the
   adding of operations. `docs/development.md` holds "Adding a Setting", the layer rules and the mocks. The earlier
   commit `docs: explain how to use the cli and upgrade firefly iii` is not in v0.1.0 and is replaced by this
   branch.
4. The 1.4.16 work, in the grouping below.

| Pull request | Commits | Version effect | Breaks a command line or output? |
| --- | --- | --- | --- |
| strict input and answers | `test(e2e): ...`, four `fix:` commits (below) | patch | yes, see below |
| usage hints | `test(e2e): ...`, `feat:` commits per hint (section 7 "Usage Hint Texts") | minor | texts only |
| `--print-fields` | `test(e2e): ...`, `feat: print ...` | minor | additive |

- Strict input and answers (branch `fix/strict-input-and-answers`), shipped as a bug fix with the commits
  `fix: fail on answers that are not json`, `fix: reject duplicate keys in a body`,
  `fix: keep prohibited on rule triggers` (1.4.22) and `fix: keep flag values out of usage errors` (1.4.28):
  - a command that printed an HTML page and exited 0 now exits 1 with the `unexpected` line. That changes the exit
    code of a misconfiguration, not of a working call, but a script that relied on exit 0 there notices it;
  - a body with duplicate keys, sent as written by v0.1.0, now exits 2 and is not sent (E8). A script that sends
    such bodies breaks; the user decided to treat it as a fix, since the old behaviour let the server pick one of
    the values;
  - a `rules update` body with `triggers[].prohibited`, refused by v0.1.0, is accepted and sent (section 14,
    overlay entry). Nothing that worked before changes. Its tests come first in the branch's `test(e2e)` commit:
    the overlay unit test (`overlay_test.go`) asserts that `client.RuleTriggerUpdate` has `Prohibited *bool`;
    the e2e test stores a rule with a negated trigger, sends a hand-written update with `"prohibited": true` and
    checks with `rules get` that the trigger is still negated. The `get | keep | update` case is tested in the
    `--print-fields` pull request, which needs the shape;
  - a usage error no longer prints the value of an argument with a dash (section 7 "Flag Values in Usage
    Errors"). Only stderr changes.
- Usage hints:
  - stderr texts change for an argument after flags, a duration without a unit and a rejected upload without a
    message;
  - help gains `batch query key:` lines (1.4.23) and the `--print-fields` entry.

  No exit code and no stdout of a working call changes.
- `--print-fields` relies on the `prohibited` entry: without it the printed shape lacks the field and the recipe
  negates triggers. So it merges after `fix/strict-input-and-answers` (1.4.22); usage hints stay independent.
- The three pull requests touch the same files: `body.go`,
  `config/usage.go`, `cli/operation.go` and the help test helper `helpFlagEntries`. Each one that merges after
  another is rebased onto it.
- `fix/strict-input-and-answers` is stacked on `fix/batch-and-input-checks` (pull request #3): it builds on the
  envelope and duplicate checks there, and merges after it.

Checks per commit:

- Every commit passes `make generate fmt lint unit-test integration-test vuln build`.
- `make docker e2e-test` runs all suites, so it fails on every commit before the last. Intermediate commits are
  checked with `make docker` and
  `go test -tags e2e -count=1 -run '^TestFirefly$/^(Setup|<enabled groups>)$' ./test/e2e/`, restricted to the groups
  enabled so far, plus `spec-routes` from step 3 on and `spec-params` from step 4 on, for example
  `^(Setup|spec-routes|spec-params|accounts)$`.
- CI gates only the head commit of the pull request, where `make e2e-test` runs everything.
- An overlay fix that changes already enabled operations is a `fix:` commit of its own. No Go code is written per
  operation.

Later spec upgrades: replace `v1.yaml`, run `make generate`, review the diffs of the generated files and of
`commands.golden`, rerun the route comparison (section 14), run all tests.

One case escapes all of these checks (1.4.15): when upstream adds a field or parameter that an overlay action
also adds, the `update` merges into the existing node and `make generate`, the overlay unit test and the drift
tests still pass. So on every upgrade each overlay action is checked by hand against the new spec, and an action
that upstream has made unnecessary is removed.

## 14. Spec and Server Drift

### Operations

Checked on 2026-12-22 against `fireflyiii/core:version-6.7.23` (the pinned digest).

- `php artisan route:list` fails on this image (a controller constructor throws `NotFoundHttpException`).
- The routes were therefore read from Laravel's route collection with a PHP script piped into `php`, without
  instantiating controllers; the harness now has it as `routes.php`.
- After normalising parameter names, the server serves 248 `api/v1` routes.
  - All 244 spec operations are served (none removed).
  - 4 routes are server-only:

| Route (`GET /v1/...`) | Server action | Operation ID (ours) | Command |
| --- | --- | --- | --- |
| `insight/expense/subscription` | as `expense/bill` | `insightExpenseSubscription` | `insight expense-subscription` |
| `insight/expense/no-subscription` | as no-bill | `insightExpenseNoSubscription` | `insight expense-no-subscription` |
| `notifications/test/{channel}` | test notification | `testNotification` | `notifications test` |
| `preferences-list/{preferenceList}` | several preferences | `getPreferenceList` | `preferences-list get` |

Decided by the user: all 4 are added through hand-written actions in `overlay.yaml`.

- Their operation IDs, parameters and schemas are ours, not upstream's. They are not in upstream's `develop` spec
  either, so a spec upgrade will not bring them.
- The two aliases copy the parameters and the response schema of `insightExpenseBill` and `insightExpenseNoBill`.
- `testNotification` takes the path parameter `channel` and has a 204 response without content (result kind
  `empty`); 6.7.23 answers `GET /v1/notifications/test/email` with 204 and an empty body (checked).
- `getPreferenceList` takes `preferenceList` (comma-separated names) and an object response.

### Request Schemas (R3-3)

Six request schemas list `required` fields they do not define. Each was checked with curl against a live 6.7.23
instance (`firefly.sh up --name arch-r3`, removed afterwards), sending only defined fields:

| Schema | Undefined `required` | Live result | Overlay entry |
| --- | --- | --- | --- |
| `AccountUpdate` | `type` | 200 without `type`; sending `type` adds a server rule (`account_role` required) | none |
| `CurrencyExchangeRateStore` | `rates` | 200 with the defined `rate`; `rates` alone gives 422 | none |
| `CurrencyExchangeRateStoreByDate` | `date` | 200 without `date`; it is the path parameter | none |
| `PiggyBankStore` | `account_id` | 422 without currency, see below | **yes** |
| `PiggyBankAccountUpdate` | `id` | the server requires the defined `account_id`; `id` alone gives 422 | none |
| `WebhookStore` | `delivery`, `response`, `trigger` | 200 with the defined plurals; singular fields give 422 | none |

`piggy-banks store` needs two overlay fixes, both confirmed live:

- `PiggyBankAccountStore` (the items of `accounts`) defines `id`, `name` and `current_amount`, but the server
  requires `accounts.0.account_id`. Add property `account_id` (string).
- `PiggyBankStore` lacks `transaction_currency_id` and `transaction_currency_code`, and the server requires one of
  them. Add both properties (string).
- With both, `{"name":...,"accounts":[{"account_id":"1","current_amount":"0"}],"target_amount":"100",
  "start_date":"2026-01-01","transaction_currency_code":"EUR"}` answers 200.

The stale `required` lists do no harm, because the strict check does not enforce `required` (section 5).

### Responses (1.4.2)

Checked with curl against 6.7.23 on PostgreSQL:

- `currencies set-primary` (`POST /v1/currencies/{code}/primary`): the spec declares 204, but the server answers 200
  with an `application/vnd.api+json` currency document. `outcome.go` maps the actual response, so the command
  works without a fix. The declared result kinds feed the help text and the batch preflight, so an overlay action
  replaces the 204 response with a 200 response holding the currency single schema. It is part of the
  generated-client commit, like the `piggy-banks store` fix.
- `currencies list-exchange-rates` (`GET /v1/currencies/{code}/cer`): the server answers 500 with
  `Method FireflyIII\Api\V1\Controllers\Models\TransactionCurrency\ListController::cer does not exist`
  (`BadMethodCallException`), on SQLite and on PostgreSQL alike. This is an upstream server bug: the route points
  to a method that does not exist. No overlay can fix it. The command stays (the route exists), and the e2e test
  asserts kind `server` (section 12).

### Server Features Missing from the Spec (1.4.4)

The user requires all API functionality and strict bodies. Where the strict check would block a server feature, an
overlay entry adds what the spec lacks; the check is not loosened. Checked with curl against 6.7.23 on PostgreSQL,
and by reading the server code in the container:

| Spec gap | Live result | Overlay entry |
| --- | --- | --- |
| `AccountUpdate` lacks `liability_direction` | PUT with `debit` on a `credit` loan: 200, changed | add the property |
| `TransactionStore` lacks `batch_submission` | POST with `true`: 200, journal not completed | add the property |
| `TransactionUpdate` lacks `batch_submission` | the server's update request reads it | add the property |
| `finishBatch` has no `apply_rules` | query `apply_rules=true` works; a JSON body field does not | add query param |
| `AttachableType` lacks 3 values | `Category` and `Transaction`: 200 | add 3 enum values |

- `liability_direction` uses the existing `LiabilityDirectionProperty` (`credit`, `debit`, `null`), as in
  `AccountStore`.
- `batch_submission` (boolean) is the only way to create the uncompleted journals that `batch finish` processes.
  The code: `TransactionJournalFactory` stores `completed` as `!batch_submission`. `UpdateRequest` also reads it;
  that was checked by code only.
- `apply_rules`: `BatchController::finishBatch` reads `$request->input('apply_rules')` and compares it with the
  string `'true'`. A JSON boolean in the body is therefore ignored (checked: the rule did not run), while the query
  value `true` works (checked: the rule renamed the journal). The overlay adds an optional boolean query parameter
  `apply_rules`, so the command is `batch finish --apply-rules`. `batch finish` answers 204, and 415 without a
  `Content-Type`, which the `Content-Type` rule of section 10 covers.
- `AttachableType` gets `Category`, `Transaction` and `Recurrence`, matching the server's `valid_attachment_models`.
  `Recurrence` passes the type check but the server's `IsValidAttachmentModel` has no branch for it, so every
  `Recurrence` id is rejected (422 `The given ID seems invalid for this model.` on `attachable_id`). That is an
  upstream bug. Its e2e coverage is kind `rejected` with the field line `attachable_id: ...`.
- Body enums are checked locally (section 5), so without these entries the CLI would reject `Category`,
  `Transaction`, `Recurrence` and `liability_direction` before sending.

Pagination (1.4.5). Of the 68 list operations whose 200 response carries `meta.pagination`, 6 lack `page` and
`limit` in the spec. Each was checked with 3 objects and `?limit=1&page=2`:

| Operation | Live result | Overlay entry |
| --- | --- | --- |
| `budget-limits list` (`/v1/budget-limits`) | `per_page` 1, `current_page` 2, `total_pages` 3 | add `page`, `limit` |
| `budgets list-limit` (`GET /v1/budgets/{id}/limits`) | same | add `page`, `limit` |
| `bills list-rule` (`GET /v1/bills/{id}/rules`) | same | add `page`, `limit` |
| `subscriptions list-rule` (`GET /v1/subscriptions/{id}/rules`) | same | add `page`, `limit` |
| `webhooks get-messages` (`.../{id}/messages`) | `per_page` 1 and `current_page` 2 echoed | add `page`, `limit` |
| `rules test` (`GET /v1/rules/{id}/test`) | `limit` ignored: all results on one page (`per_page` 31337) | none |

- Without a `limit`, the server pages by 50 (`budget-limits list`: `per_page` 50).
- `webhooks get-messages` had no messages to show a second page; the echoed `per_page` and `current_page` show
  that the server reads both parameters.
- Both parameters are added like the spec's own: `limit` and `page`, `integer` (`int32`), optional, appended after
  the operation's existing query parameters in the spec's usual order, `limit` first. So the flags read
  `--limit`, then `--page` (in help and in `commands.golden`; for `budget-limits list` after `--start` and
  `--end`).
- These fixes, the `apply_rules` parameter and the `set-primary` response are `update` actions on targets below an
  existing operation (for example `$.paths['/v1/budget-limits'].get.parameters`); the Overlay Reading Rule covers
  them.

### Query Parameter Check (1.4.8)

A filter the server silently ignores is the worst drift for a CLI: the command succeeds and the result is wrong.
So every query parameter of the spec was compared mechanically with what the server reads.

- Method: a PHP script, piped into `php` in the 6.7.23 container like `routes.php`, walks Laravel's route
  collection. For each `api/v1` route it takes, by reflection, the source of the controller action and of every
  request class the action takes, with their traits, parents and (for `AggregateFormRequest`) every sub-request of
  `getRequests()`. It collects the keys read through request accessors (`get`, `query`, `input`, `has`, `boolean`,
  `convert*`, `parameters->get`, ...) and the keys of validation rules. A Python script then compares those keys
  with the spec's query parameters (names without `[]`).
- Coverage: 243 of the 244 spec operations (`currencies list-exchange-rates` has no server method, section 14),
  364 query parameters.
- Direction "spec parameter not read by the server": reliable. 15 hits, each checked live or by reading the code:
  - `summary get-basic` `currency_code`: the server reads `code` (`CurrencyCodeRequest`). Live: `code=NOPE` gives
    422, `currency_code=NOPE` gives 200 unfiltered. Overlay: rename the parameter to `code`; the flag becomes
    `--code` by the mechanical rule.
  - `accounts list-transaction`, `bills list-transaction`, `subscriptions list-transaction` `type`: the server
    reads `types` (`ObjectTypeApiRequest` through `PaginationDateRangeRequest`). Live on the account list:
    `type=deposit` is ignored, `types=withdrawal` filters, `types=bogus` gives 422. The bill and subscription
    lists use the same request (checked by code). Overlay: rename the parameter to `types` (same scalar enum);
    the flag becomes `--types`.
  - `page` and `limit` on single-object reads (`exchange-rates get`, `get-on-date`, `tags get`): meaningless there;
    left as they are.
  - `search accounts` `limit`/`page` and `rule-groups test` `limit`, `search_limit`, `triggered_limit`: known ignored
    parameters (section 14); left as they are, documented.
- Direction "server reads a key the spec lacks": not reliable statically. The rule-key pattern also matches output
  arrays and type maps, giving hundreds of false hits. Only findings confirmed live are acted on:
  - `chart get-account-overview` filters by `accounts[]` (live: `accounts[]=<A>` returns only account A). Overlay:
    add it as on `chart get-balance` (array of `int64`, exploded); the flag is `--accounts`.
  - The other autocomplete routes and `available-budgets list` pass through the same generic `types` request; an
    effect there was not checked, and nothing is added.
- Further 1.4.8 fixes from live findings:
  - `--preselected empty` (`chart get-account-overview` and `chart get-balance`, two inline parameters): in the spec
    enum, but 6.7.23 answers 422 `The selected preselected is invalid.` on both (checked live on both). Overlay:
    remove `empty` from both enums, so the local enum check rejects it with exit 2. A value the server never accepts
    is no API functionality.
  - `BudgetLimitStore.currency_id`: the spec says string; the server answers 500 for `"currency_id":"1"` and 200
    for `1`. Overlay: type `integer`, so the strict check accepts the only form that works.
    `currency_code` keeps working.
  - Read-modify-write of a limit (1.4.9): `budgets get-limit` returns `currency_id` as a string ("1"), which the
    strict check of `store-limit` rejects (`currency_id: expected number, got string`). Pipes drop it, or convert it
    with `jq '.data.attributes | {start, end, amount, currency_id: (.currency_id | tonumber)}'`, or send
    `currency_code` instead. Updating a limit takes a string (`BudgetLimitUpdate` was checked with a string).
  - Checked with a string `currency_id`, all answering 200: `AccountStore`, `BillStore`,
    `BudgetStore.auto_budget_currency_id`, `TransactionSplitStore`, `PiggyBankStore.transaction_currency_id`,
    `BudgetLimitUpdate`.
  - Checked in 1.4.9, one request per schema, all answering 200 with a string currency id: `AccountUpdate`,
    `BillUpdate`, `BudgetUpdate.auto_budget_currency_id`, `PiggyBankUpdate` (200 with a string and with an
    integer), `RecurrenceTransactionStore` and `RecurrenceTransactionUpdate` (in `recurrences store` and
    `update`), and `UserGroupUpdate.primary_currency_id` (200 with a string and with an integer). All of them keep
    `string`, because read-modify-write pipes get strings from the server. `BudgetLimitStore` stays the only
    integer.
- The check moves into the repository (1.4.9), like the route comparison:
  - `test/e2e/firefly/params.php` (the reflection script) and a subcommand `firefly.sh params [--name]`, which
    prints one JSON line per `api/v1` route: method, path and the keys the action reads.
  - The Go e2e test `TestFirefly/spec-params` runs it on the shared instance. It compares the keys with the flags of
    `cmd/internal/compose/testdata/commands.golden`, which holds the spec after the overlay, so the test needs no
    JSONPath and no overlay logic of its own. Full specification, golden line format and the known-ignored table:
    section 12 "Drift Tests".
  - The reverse direction (server keys the spec lacks) is not asserted, because the static extraction is too noisy
    there (above).
  - No Python in the repository. The check is static and can miss keys read in other ways; a missed key shows up as
    a failure, and either the script or the known list then gets a reasoned change.
  - Commits (1.4.10): `params.php` and `firefly.sh params` go into the harness commit as a `fixup!`; the test goes
    into step 2 with the other e2e tests. It passes from the plumbing commit on, where `commands.golden` first
    exists.

### Request Bodies Against the Server (1.4.21)

The technical writer found a rule trigger losing its `prohibited`. So every JSON body was compared with what
6.7.23 reads, for all 46 operations with a JSON body.

- Method: a PHP script in the container, built like `params.php`, collects for every POST and PUT route the names
  that the request classes read: every segment of the validation rule keys (`triggers.*.prohibited` gives
  `triggers` and `prohibited`), the array keys read (`$x['prohibited']`) and the getter names. A Python script
  compares them with all field names of the body type at every depth, with the overlay. Nested elements were also
  compared with the element type of the `get` answer.
- Noise: `account_id`, `accounts`, `current_amount` and `user_group_id` appear in nearly every request from
  shared code and are ignored. The static check also gives false positives: the recurrence `bill_id` looks
  unread, but a service trait reads it. Every finding below was therefore checked live, or is marked as not
  checked.

Overlay entry (data loss, checked live), commit `fix: keep prohibited on rule triggers` of the
`fix/strict-input-and-answers` pull request, with its tests first (section 13). The property is copied from
`RuleTriggerStore.prohibited` of `v1.yaml` without a change, so a diff against upstream shows only the missing
field. The description is the same string, folded onto two lines for the 120-character YAML limit:

```yaml
- target: $.components.schemas.RuleTriggerUpdate.properties
  description: >-
    6.7.23 reads prohibited on update as on store; without it get | update loses the negation of a trigger.
  update:
    prohibited:
      type: boolean
      example: false
      default: false
      description: If 'prohibited' is true, this rule trigger will be negated. 'Description is' will become
        'Description is NOT' etc.
```

- Outcome test: `overlay_test.go` asserts that `client.RuleTriggerUpdate` has the field `Prohibited *bool` with the
  JSON name `prohibited` (`default` does not change the Go type: the field stays optional, and an update without it
  leaves the stored value as it is, checked live).
- Proof that the server applies it: a hand-written `PUT` with `"prohibited": true` answered 200, and `get` showed
  the trigger negated (1.4.21).

- `rules store` needs no entry: `RuleTriggerStore` has `prohibited`, and a store with it works (checked live).
- Today the strict check refuses a hand-written update body with `prohibited`, although the server accepts it
  (checked live); the entry fixes that too.

(a) The server reads it, our body type lacks it:

| Operation | Field | `get` returns it | Consequence | Checked |
| --- | --- | --- | --- | --- |
| `rules update` | `triggers[].prohibited` | yes | lost in `get \| update`, rule negated | live; overlay entry |
| `accounts store`, `update` | `object_group_id`, `object_group_title` | yes | cannot be set by the CLI | live |
| `accounts update` | `type` | yes | cannot be changed; sending it adds a rule (section 14) | live (1.4.3) |
| `attachments update` | `attachable_id`, `attachable_type` | yes | cannot be moved by the CLI | static |
| `bills`, `subscriptions` store and update | `order` | yes | cannot be set by the CLI | static |
| `recurrences store`, `update` | names next to ids (`source_name`, `category_name`, ...) | yes | ids work | static |
| `transactions store` | `latitude`, `longitude`, `zoom_level` | yes | cannot be set by the CLI | live |

- "live" in the last column means the server applies the field when it is sent (1.4.22, by a raw request on
  store: the account joined the object group, the split got its location). None of these rows loses data (below).
- Recommendation: an overlay entry only for `prohibited`, because only there a user loses data. The "cannot be
  set" rows become entries only if a user needs them, each with a test that the server applies the value.

#### Kept or Lost in `get | update` (1.4.22, checked live)

For every update operation, the fields of the `get` answer that the update body lacks were listed from the spec.
Each stored one was checked on 6.7.23 in two ways, each followed by a `get`: an update of an unrelated field alone
(a name or title), and a full `get | keep($shape) | clean | update` with the shape of the body type plus overlay.

| Operation | Fields the body lacks | Update alone | `get \| keep \| update` |
| --- | --- | --- | --- |
| `accounts update` | `object_group_id`, `object_group_title`, `object_group_order` | kept | kept |
| `accounts update`, liabilities | `liability_direction` (`credit` and `debit`), `type` | kept | kept |
| `attachments update` | `attachable_id`, `attachable_type` | kept | kept |
| `bills update`, `subscriptions update` | `order`, `object_group_order` | kept | kept |
| `budgets update` | `currency_id`, `currency_code` (with EUR and with USD) | kept | kept |
| `budgets update` | `object_group_id`, `object_group_title` | not checked | not checked |
| `recurrences update` | `type`; per transaction the names, `subscription_id`, `foreign_currency_code` | kept | kept |
| `recurrences update` | `repetitions[].id` | kept | kept |
| `rules update` | `rule_group_title` | kept | kept |
| `rules update` | `triggers[].prohibited` | kept | lost; overlay entry above |
| `transactions update`, two splits | `latitude`, `longitude`, `zoom_level`, `import_hash_v2` | kept | kept |
| `transactions update` | `recurrence_id`, `recurrence_count`, `recurrence_total` | kept | kept |
| `transactions update` | `original_source` | not checked | not checked |
| `user-groups update` | `members` | not checked | not checked |

- Not checked, with the reason: no store or update body sets the budget object group, and the test budgets had
  none; the server stored `original_source` as `null` even when a store sent it; members of a user group are not
  set through these bodies. Each stays "not checked" until a test can create the value.
- Recurrences: an update without `transactions` is refused (422 `Need at least one transaction.`), so "alone" sent
  the title plus `transactions: [{"id": "1", "description": "..."}]`; the other transaction fields stayed. The
  transaction with a recurrence link was made by `recurrences trigger`.
- Bills: the server renumbers an `order` of 0 to 1, 2, ... by itself, with or without an update.
- The other fields of the comparison are computed by the server (balances, `pc_*` amounts, currency names and
  symbols, `spent`, `paid_dates`, `next_expected_match`, `percentage`, timestamps) or are ids that an update
  replaces (rule trigger and action ids, section 7). They are not stored as sent, so nothing can be lost.
- Counterexamples from earlier rounds stay as recorded: `users update` and the splits that a
  `transactions update` deletes when their journal ids are missing (both in "Server Facts for Test Authors"
  below). Both are about fields or items the body has, not about fields it lacks.

(b) Our body type has it, the server ignores it (a silent no-op):

| Operation | Field | `get` returns it | Checked |
| --- | --- | --- | --- |
| `currencies store`, `update` | `primary` | yes | live: no change; use `set-primary` |
| `link-types store` | `editable` | yes | live: `editable: false` is stored as `true` |
| `piggy-banks update` | `currency_id`, `currency_code` | yes | live: no change, nor with `transaction_currency_*` |
| `piggy-banks store` | `active`, `id` | yes | static |
| `budgets store-limit`, `update-limit` | `period` | yes | static |
| `webhooks update` | `secret` | yes | static; the secret cannot be changed |
| `budgets update-limit`, `transactions update`, `users`, `preferences` | read-only fields | yes | static; harmless |

- These pass the strict check and change nothing. They are listed in `docs/known-limits.md`; no entry, since an
  entry would only remove a field and change nothing for the user.

A repeatable drift test, like `spec-params`, is possible once `--print-fields` exists:

- it would compare the shape of every JSON-body operation with the names a `body.php` reports;
- it needs two known lists, one per direction, because of the noise and the false positives above;
- it can only flag names, not prove effects, so every new finding still needs a live check.
Effort: about a day. Not specified yet.

### Server Facts for Test Authors (1.4.5 to 1.4.8, 1.4.16)

- Read-modify-write (1.4.16, checked live): the server refuses `virtual_balance: "0"` on asset and liability
  accounts and empty strings such as a recurrence's `description: ""`. The splits of a transaction answer are not in
  stored order. Rule updates replace triggers and actions. Details and recipes: section 7 "Read, Change, Write
  Back".
- Transaction splits (1.4.17, found by the technical writer on 6.7.23):
  - `transactions update` with the journal ids of only some splits deletes the splits left out;
  - without any journal id, an update of a transaction with several splits reports success but changes nothing;
  - with several splits, `group_title` is required.
  - The `--print-fields` recipe of section 7 cannot lose splits: `keep` filters fields, never array items, so
    every split of the `get` answer goes back with its `transaction_journal_id` and with `group_title`, and the
    changed split is chosen inside a `map`. Hand-written bodies must list every split with its journal id, which
    `docs/known-limits.md` warns about.

Checked against 6.7.23 on PostgreSQL; none of these is a CLI fix:

- Users (1.4.12, checked live on a second user, never on the owner):
  - Corrected in 1.4.15 (checked live by the developer and the architect, also in the server code):
    - With any valid `role` in the body, the user keeps the role they have. The value does not change it: `demo` on
      an `owner` leaves `owner`.
    - Without `role`, the role is removed.
    - After that, the API cannot give a role back, because a `role` in a later update is not applied.
    - 1.4.12 wrongly said that a `role` in the body is always ignored and the role always lost.
  - `users update` without `blocked` resets `blocked` to `false`.
  - So an owner update with `role` is harmless, and one without `role` locks the owner out of every admin operation
    for good. The
    `docs/known-limits.md` warns about it, as for tags. The CLI sends what the user wrote; it does not block the
    request, because refusing a valid API call is not the CLI's job. The e2e tests run it only on a user they
    created.
- Data, export and destroy (1.4.12):
  - `data export-piggies` answers 500 as soon as a piggy bank exists, with the message `Internal Firefly III
    Exception: [b] Piggy bank repetitions are EOL.` (JSON with the `Accept` of 1.4.12). Covered: kind `server`.
  - `data export-transactions` rejects a one-day range (start equal to end), and returns unfiltered data for an
    unknown account id in `--accounts`.
  - The CSV exports have quirks: rows shorter than the header, shifted rule columns, and a `'` in front of negative
    amounts. The CLI passes the bytes unchanged.
  - `data destroy --unused` affects only account kinds; `data destroy --objects rules` also removes the rule
    groups.
- `currencies list-available-budget`, `list-recurrence` and `list-rule` answer 500 once such objects exist for the
  currency (found by the developer), and 200 with an empty list before (checked live, 1.4.15). Covered: kind
  `server` with the objects, and an empty list without.
- `piggy-banks store` answers with type `piggy_banks`, while get and list answer `piggy-banks`. Output is passed
  through unchanged.
- `release-notes get` needs no internet; an unknown version answers 200 with null notes.
- `cron get` accepts `--force` (sends `force=true`), but the server rejects `force=1` with 422.
- Tags (1.4.8):
  - The path value of `tags get`, `update` and `delete` is matched as a tag name first, then as an id. So
    `tags delete 1` deletes a tag named `1` if one exists, not the tag with id 1. `docs/known-limits.md` warns
    about it. The help text is not changed, because it comes from the spec and per-operation help
    notes would be hand-written per operation.
  - A tag whose name contains `/` is reachable only by its id.
- Chart, insight and summary (1.4.8):
  - `chart get-account-overview` without `--preselected` shows the accounts of the preference `frontpageAccounts`,
    and the GET creates that preference when it is missing.
  - Insight operations ignore unknown ids in their filters and return unfiltered sums with 200; `chart get-balance`
    answers 422 for them.
  - `--accounts` on transfer insights: `transfer-total`, `transfer-tag` and `transfer-no-tag` match only the
    destination account; `transfer-asset`, `transfer-category` and `transfer-no-category` match either side.
  - An end before the start gives the untranslated message `validation.after_or_equal`.
  - `monetary_value` in the summary is a string; the spec says number. Output is passed through unchanged, so this
    affects no CLI check.

- Webhooks (1.4.7):
  - An unknown webhook id answers 401 `Unauthenticated.` (`AuthenticationException`) with a valid token, for get,
    update, delete, submit and the messages. The body is the same as for a real authentication failure (checked:
    an unknown account id answers 404). The adapter cannot tell the two apart, so the CLI prints
    `error: firefly api: unauthorized: Unauthenticated.; check FIREFLY_TOKEN`. The misleading hint is accepted:
    the CLI must not guess from the path, and the line is still true about what the server said. Upstream bug;
    tests assert this line.
  - `webhooks update` needs `triggers`, `responses` and `deliveries` (422 without them), although
    `WebhookUpdate` requires nothing. Read-modify-write strips keep the three fields.
  - A message that belongs to another webhook answers 500 (kind `server`), not 404.
  - `webhooks store` accepts `http://` URLs, and stores `active: false` when `active` is not sent.
- Search and autocomplete (1.4.7):
  - `search accounts` ignores `limit` and `page`.
  - `autocomplete get-transaction-types` ignores `limit` when no `--query` is given.
  - `search count-transactions` matches `--description` exactly, not as a substring.

- `recurrences list-transaction` and `link-types list-transaction` do not filter by the parent object (upstream
  bugs); the date and type filters work. Covered: the list contains the test's own transaction.
- `recurrences trigger <id> --date <date>`: the spec already marks `date` as required, so `LoadOperation` reports
  `missing flag --date` (exit 2) and the CLI never sends it without one. Sent without `date`, the server would fail
  with 500 `Call to a member function format() on null`. `--date bogus` gives 422; no `Content-Type` gives 415,
  which the `Content-Type` rule of section 10 covers.
- `rule-groups test` ignores `limit` like `rules test` (`per_page` 31337), although the spec lists `limit` and
  `page`. Covered: the own transaction is contained.
- `rules validate-action-expression --expression <x>` answered `{"valid":true}` for every expression tried; without
  `--expression` (required in the spec) `LoadOperation` reports the missing flag, and the server would answer 422.
- A rule stored without triggers is rejected with its error on the field `title`, not on `triggers`.
- Deleting a rule group deletes its rules. Deleting a link type leaves its transaction links in place.
- Link types: `name`, `inward` and `outward` must each be unique.
- Transaction links: an unknown `outward_id` gives two messages on one field; they print in the server's order
  (section 7).
- Recurrence store: `destination_name` is not in the spec (strict: exit 2) and is ignored by the server anyway. A
  destination is given as `destination_id` of an expense account.
- Recurrence update: `PUT /v1/recurrences/{id}` needs `transactions` (422 `Need at least one transaction.`),
  although `RecurrenceUpdate` requires nothing. The read-modify-write strip keeps the transaction ids:
  `jq '.data.attributes | {title, transactions: [.transactions[] | {id}]} | del(..|nulls)'`. No overlay entry: the
  strict check does not enforce `required` (section 5), so marking it required would change nothing locally.

- `budgets get-limit <id> <limitId>` with a limit of another budget answers 500, not 404, with the message
  `Internal Firefly III Exception: 20028: The budget limit does not belong to the budget.` Covered: kind `server`
  with that message.
- A bill stored without `active` comes back with `active: false`. Tests that need an active bill send
  `"active": true`.
- Budget limit dates must be before 2038-01-17. A start or end on or after that date gives 422 on both fields
  (`The start must be a date before 2038-01-17.`). `2038-01-16` is accepted.
- `attachable_type: Transaction` takes the id of an internal `transactions` row, which the API never shows: a
  split carries `transaction_journal_id`, but no row id (checked in the transaction response). The server converts
  the row id to its journal (`AttachmentFactory`) and stores the attachment on the journal. A CLI user attaches to
  a split with `attachable_type: TransactionJournal` and the split's `transaction_journal_id`, which has the same
  result. The value `Transaction` stays in the overlay, because the server accepts it. Its e2e coverage is kind
  `rejected` with `attachable_id: ...` for an id the test does not own.

### Overlay Reading Rule (R4-1, rewritten in 1.4.9)

How oapi-codegen v2.9.0 applies an overlay (`internal/overlay/apply.go`), and so what each planned fix must use:

- `update` merges into every node its target selects: mappings merge key by key, recursively; sequences get the
  update's items appended; scalars are replaced. An update never removes anything.
- `remove` deletes every node its target selects from its parent.
- Targets are RFC 9535 JSONPath, including filters such as `parameters[?@.name=='currency_code']`.
- Actions apply in file order, so a `remove` before an `update` on the same node replaces it: `unused` removes its
  array schema, then sets `{type: boolean}`.
- `output-options.overlay.strict: true` makes generation fail when a target selects nothing. Both configs set it,
  so a spec upgrade that drops a patched parameter fails `make generate` instead of silently skipping a fix.

Consequences for the planned fixes: a rename is an `update` of the scalar `name` on the parameter selected by a
name filter. An enum value is dropped with a `remove` on `enum[?@=='empty']`. A response is replaced by an
`update` that adds `200` and a `remove` of `responses['204']`. An index target such as `parameters[3]` is never
used, because after a spec upgrade it would silently hit another parameter.

The route comparison test and the completeness test read `overlay.yaml` by one rule:

- Actions whose target is exactly `$.paths`: only `update` is accepted; its value is a path map, and every method
  of every path in it counts as an added operation.
- Actions whose target is `$.paths['<path>']` or `$.paths['<path>'].<method>`, the path-item and operation levels:
  forbidden, `update` and `remove` alike, because they could add or delete an operation unseen. The test fails on
  them. An added operation is always a whole path entry under `$.paths`.
- Actions strictly below an operation (`$.paths['<path>'].<method>.parameters...`, `.responses...`, filters
  included): `update` and `remove` are accepted. They modify an operation that exists and add or delete none.
- Actions on `$.components...` are ignored by these two tests.
- Every other target fails the test (1.4.12), because it could change paths in a form the classifier does not
  understand: `$`, `$['paths']`, `$..x`, `$.*`, `$[*]`, and any root other than `$.paths` and `$.components`.
- A wildcard or filter in the path or method segment (`$.paths[*]...`, `$.paths['/x'][*]...`, `$.paths[?...]`)
  fails the test (1.4.10), because the test cannot tell which operations it reaches. Filters are allowed only
  strictly below an operation.
- Exactness: strict mode guarantees at least one match per target. "Exactly one" for renames and removals is
  asserted on the outcome, not on the node count. A unit test in the adapter checks the effect of every fix in the
  generated descriptors and types: the parameter names `code` and `types`, the `preselected` values without
  `empty`, `Unused *bool`, the `set-primary` result kinds, `CurrencyId *int` in `BudgetLimitStore`, the added
  properties and parameters, and the 4 added operations. A fix that hit nothing or the wrong node fails it.

Proof (1.4.9): the complete overlay with all 26 planned actions is in the scratchpad at
`/private/tmp/claude-501/s/155706425029/scratchpad/overlay/overlay.yaml`,
built from the vendored spec by `build.py` next to it. Generated with oapi-codegen v2.9.0 in strict mode, both runs
succeed, the result passes `go vet`, and the table has 248 entries. Effects checked in the generated code:

| Fix | Generated result |
| --- | --- |
| `summary get-basic` rename | `GetBasicSummaryParams.Code` with `form:"code"`; no `currency_code` |
| `types` renames (3 lists) | `form:"types"` in all three `Params` |
| `preselected` without `empty` (2 charts) | enum constants and descriptor values `all`, `assets`, `liabilities` |
| `accounts[]` on `chart get-account-overview` | `Accounts *[]int64` with `form:"accounts[]"` |
| `unused` | `Unused *bool` with `form:"unused"` |
| `set-primary` 200 | descriptor result `application/vnd.api+json` (kind JSON) |
| `apply_rules` | `FinishBatchParams.ApplyRules *bool` |
| `limit`, `page` on 5 lists | one `Limit *int32` and one `Page *int32` in each `Params` |
| `BudgetLimitStore.currency_id` | `CurrencyId *int` |
| piggy-bank fixes | `PiggyBankAccountStore.AccountId`; `PiggyBankStore.TransactionCurrencyId` and `...Code` |
| `liability_direction` | `AccountUpdate.LiabilityDirection *LiabilityDirectionProperty` |
| `batch_submission` | `BatchSubmission *bool` in `TransactionStore` and `TransactionUpdate` |
| `AttachableType` | 9 values, `Category`, `Recurrence` and `Transaction` added |
| 4 added operations | 4 entries; `testNotification` without result body, `getPreferenceList` JSON |

### Policy for Later Drift

- A server-only route becomes a command only through an overlay action that adds its operation.
- A spec operation the server no longer serves is moved to a documented exclusion list in the completeness test,
  with the reason and the server version; its e2e test asserts the kind `not-found` or `unexpected`.
- The route comparison is the e2e test `TestFirefly/spec-routes` (section 12 "Drift Tests"). It is committed in
  step 2 and passes from the generated-client commit on. A new image digest shows drift at once.

## 15. What This Does Not Do

- No automatic pagination: list commands return one page, selected with `--page` and `--limit`; scripts loop on
  `meta.pagination.total_pages` (example in section 7).
- No retries, no rate limiting, no parallel batch requests.
- No output formats other than the API's; `jq` does the shaping.
- No client-side validation of date or UUID formats; the server validates them. Enum values are checked locally.
- No enforcement of the spec's `required` lists; the server enforces them.
- No form-urlencoded bodies; JSON covers every body.
- No `X-Trace-Id` header parameter.
- No merging of command-line parameters into batch lines; no whole-batch pre-validation.
- No relaxed body mode: unknown fields are always rejected (decided).
- No spec linting and no `vacuum` gate (user decision, 1.4.12): the vendored spec stays byte-identical to the pinned
  upstream file, for maximum comparability, so that an upstream change is easy to spot. It is never fixed or
  altered for lint or style; yamllint ignores exactly `api/firefly-iii/v1.yaml` (one ignore entry, approved by the
  user).
- No `lines` example command; it goes with the other template examples.

## 16. Risks and Trade-offs

| Risk | Probability | Impact | Mitigation |
| --- | --- | --- | --- |
| server needs fields the spec lacks; strict check rejects them | High | Medium | overlay entries (section 14) |
| oapi-codegen template data changes on upgrade | Medium | Medium | regenerate check, adapter tests |
| generated table outside lint and coverage | Certain | Low | structure and import test (E4) |
| our overlay operations disagree with the server | Medium | Low | their e2e tests |
| server gains or loses routes with a new image | Medium | Medium | route comparison in e2e (section 14) |
| an upstream `operationId` rename changes a command name | Medium | Medium | golden list diff in review |
| a batch partly applied before a failing line | Certain | Low | per-line `result`, documented |
| a timed-out batch request was applied | Low | Medium | `unknown` result, documented |
| domain errors hide a status a user needs | Low | Low | status logged at debug level |
| `--token` leaks through the process list | Medium | Medium | `docs/reference.md` recommends env or file |
| a stalled upload hangs | Low | Low | SIGINT, documented |

- The oapi-codegen template data (`OperationDefinition`) is not a stable API. The template is small, and
  `make generate`, the structure test and the adapter tests catch a break on a Dependabot update.
- Strict checking makes the CLI stricter than the server. That is the user's decision. Users who hit a missing
  field get a message that names it; an overlay entry fixes it for everyone.

Observations (R4-8, R4-9):

- `ErrTransport` covers dial, TLS, timeout, reset and cancellation alike, so batch reports dial and TLS failures as
  `unknown` although nothing was sent. This is conservative and safe. If a precise `invalid` is wanted later,
  `httptrace.ClientTrace.WroteRequest` in the adapter can tell the cases apart.
- The destructive rules start about eleven `fresh` instances per run besides the shared one, each with its own
  PostgreSQL container, migrations and token bootstrap. Measured locally with the images already pulled: 8.2 to
  8.4 seconds per instance, PostgreSQL ready after about 2 seconds. Measure the CI e2e job time once the destructive
  suites exist. If it becomes a problem, group global-state operations that do not interfere into fewer test
  functions.

Migration paths:

- A rename on upgrade can be kept stable with an override entry, so old command names survive.
- A new domain error kind is a new sentinel plus a row in `outcome.go` and `firefly_errors.go`.
- Parallel batch: a change inside the handler's batch run. Pagination: a handler loop over `meta`.

## 17. Decisions

All decisions are taken by the user; no escalation is open.

### E8: Duplicate Keys Inside a Body (Decided, 1.4.16)

The user decided: duplicate keys inside a JSON body are refused, at every level, like every other duplicate.

- Single run: exit 2, nothing sent. Example: `echo '{"name":"A","name":"B"}' | ff3 accounts update 42` gives
  `error: usage error: -: invalid request: duplicate fields: name`.
- Batch: the line is `invalid` with `"error":"duplicate fields: name"`; the other lines are still sent.
- Reason text and path form as for unknown fields (section 5): all duplicate keys of one input, sorted, in one
  error, for example `duplicate fields: name, transactions[0].amount`. Duplicates are reported before unknown
  fields, wrong types and enum values.
- Why: the strict check promises that the checked body is the sent body. With a duplicate key the server (PHP's
  `json_decode`, last value wins) may apply a value the input's reader did not expect.
- It ships as a bug fix, together with the non-JSON answers (section 13). v0.1.0 rejects no duplicate key anywhere.

### E7: Proxy Support (Decided, 1.4.13)

The user decided: no proxy support.

- The CLI ignores `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY` and similar variables, unlike Go's default transport
  (`http.ProxyFromEnvironment`). A Firefly III server that is reachable only through a proxy cannot be used.
- Reason: the template principle "only the main reads the process environment"; reading the variables in the
  adapter would bend it in substance, and a proxy setting was not wanted.
- `docs/reference.md` says so in its settings section.
- Code: none to change; the implemented transport sets no `Proxy`.

### Decided

| Item | Decision |
| --- | --- |
| E1, E2: names and "hand-written per operation" | option A plus the naming rules and the 10 overrides of section 7 |
| E3 1: operation parameters are flag-only | approved |
| E3 2: flag names derived in the handler | approved |
| E3 3: second configuration call `LoadOperation` after the services exist | approved |
| E3 4: port result with HTTP status and content type | rejected; redesigned as a domain outcome (C6) |
| E4: generated declarations and typed calls outside lint and coverage | option a accepted, with the structure test |
| E5: server-only routes | all 4 added through hand-written overlay entries (section 14) |
| E6: JSON bodies | strict: known fields type-checked, unknown fields rejected; single run exit 2, nothing sent |
| R3-1: strict check in batch mode | per line: invalid lines not sent, reported `invalid`, others sent, exit 1 |
| commit order | harness, all e2e tests, client, plumbing, one `feat` per group |
| upstream spec (1.4.12) | never fixed or altered for lint or style; byte-identical to a pinned commit |
| overlay scope (1.4.12) | only what the CLI needs to work; no `vacuum` gate; one yamllint ignore for `v1.yaml` |
| E8: duplicate keys inside a body (1.4.16) | refused at every level; exit 2, or an `invalid` batch line |
| single run with a JSON answer that does not parse (1.4.33) | fails with exit 1, like a batch |
| E7: proxy support (1.4.13) | none; `HTTPS_PROXY` and similar variables are ignored; `docs/reference.md` says so |

What E1 option A means:

- Per operation, the hand-written parts are its line in the pending list (removed by its feature commit) and, where
  needed, an override or an overlay entry.
- The template stays free of logic (section 3).
- The names come from the rules in `handler/firefly_names.go`, which is hand-written and linted, and are fixed by
  `commands.golden`.

What the E3 point 4 redesign means:

- The port returns `FireflyResult{Kind, Body}` with the kinds JSON, binary and empty, or a typed domain error
  (section 8).
- `outcome.go` in the adapter maps status and content type; nothing of HTTP reaches the domain or the handler.
- The handler maps the error types to the exit code, the stderr message (the `check FIREFLY_TOKEN` hint keys off
  `ErrUnauthorized`) and the batch `kind`. Batch lines carry `result` and `kind`, no status.
- The user did not choose the variant that keeps the status as an informational detail.

## 18. Recommendation

Build the architecture above:

- generated models, client and a logic-free binding table in `internal/adapter/firefly`;
- hand-written, linted binding, strict body checks, outcome mapping, transport and error handling;
- a port in domain terms, and a pass-through domain that also provides the command catalogue;
- one handler for all groups, with names from the rules and overrides of section 7;
- flag-only operation parameters parsed in `config` in a second phase;
- features enabled group by group by shrinking the pending list, after all e2e tests are committed.

Confidence:

- **High** for the layering and the generation (verified for 244 operations plus an overlay-added one), the
  reflection binding (prototyped), the names (applied to all 248 operations, 0 collisions, reproduced by the
  reviewer) and the operation-level drift (checked against the running server).
- **High** for the request schemas checked live (section 14): the six with undefined required fields, the server
  features missing from the spec, and the currency id types. The overlay with every fix was generated and checked.
- **Medium** for further field-level drift: with strict checking, every field the spec lacks needs an overlay entry,
  and only e2e tests and use will show how many more there are.

## Appendix A: All Commands

248 commands with their path arguments. `override` marks a name set by hand (section 7, rule 9); `overlay` marks one
of our 4 operations (section 14). Flags are in the golden file (section 7).

```text
about get                                                         getAbout
about get-current-user                                            getCurrentUser
accounts delete <id>                                              deleteAccount
accounts get <id>                                                 getAccount
accounts list                                                     listAccount
accounts list-attachment <id>                                     listAttachmentByAccount
accounts list-piggy-bank <id>                                     listPiggyBankByAccount
accounts list-transaction <id>                                    listTransactionByAccount
accounts store                                                    storeAccount
accounts update <id>                                              updateAccount
attachments delete <id>                                           deleteAttachment
attachments download <id>                                         downloadAttachment
attachments get <id>                                              getAttachment
attachments list                                                  listAttachment
attachments store                                                 storeAttachment
attachments update <id>                                           updateAttachment
attachments upload <id>                                           uploadAttachment
autocomplete get-accounts                                         getAccountsAC
autocomplete get-bills                                            getBillsAC
autocomplete get-budgets                                          getBudgetsAC
autocomplete get-categories                                       getCategoriesAC
autocomplete get-currencies                                       getCurrenciesAC
autocomplete get-object-groups                                    getObjectGroupsAC
autocomplete get-piggies                                          getPiggiesAC
autocomplete get-recurring                                        getRecurringAC
autocomplete get-rule-groups                                      getRuleGroupsAC
autocomplete get-rules                                            getRulesAC
autocomplete get-subscriptions                                    getSubscriptionsAC
autocomplete get-tag                                              getTagAC
autocomplete get-transaction-types                                getTransactionTypesAC
autocomplete get-transactions                                     getTransactionsAC
autocomplete get-transactions-with-meta                           getTransactionsWithMeta
available-budgets get <id>                                        getAvailableBudget
available-budgets list                                            listAvailableBudgets
batch finish                                                      finishBatch
bills delete <id>                                                 deleteBill
bills get <id>                                                    getBill
bills list                                                        listBill
bills list-attachment <id>                                        listAttachmentByBill
bills list-rule <id>                                              listRuleByBill
bills list-transaction <id>                                       listTransactionByBill
bills store                                                       storeBill
bills update <id>                                                 updateBill
budget-limits list                                                listBudgetLimit
budgets delete <id>                                               deleteBudget
budgets delete-limit <id> <limitId>                               deleteBudgetLimit
budgets get <id>                                                  getBudget
budgets get-limit <id> <limitId>                                  getBudgetLimit
budgets list                                                      listBudget
budgets list-attachment <id>                                      listAttachmentByBudget
budgets list-limit <id>                                           listBudgetLimitByBudget
budgets list-limit-transaction <id> <limitId>                     listTransactionByBudgetLimit              override
budgets list-transaction <id>                                     listTransactionByBudget
budgets list-transaction-without-budget                           listTransactionWithoutBudget
budgets store                                                     storeBudget
budgets store-limit <id>                                          storeBudgetLimit
budgets update <id>                                               updateBudget
budgets update-limit <id> <limitId>                               updateBudgetLimit
categories delete <id>                                            deleteCategory
categories get <id>                                               getCategory
categories list                                                   listCategory
categories list-attachment <id>                                   listAttachmentByCategory
categories list-transaction <id>                                  listTransactionByCategory
categories store                                                  storeCategory
categories update <id>                                            updateCategory
chart get-account-overview                                        getChartAccountOverview
chart get-balance                                                 getChartBalance
chart get-budget-overview                                         getChartBudgetOverview
chart get-budget-overview-with-limits                             getChartBudgetOverviewWithLimits
chart get-category-overview                                       getChartCategoryOverview
configuration get                                                 getConfiguration
configuration get-single <name>                                   getSingleConfiguration
configuration set <name>                                          setConfiguration
cron get <cliToken>                                               getCron
currencies delete <code>                                          deleteCurrency
currencies disable <code>                                         disableCurrency
currencies enable <code>                                          enableCurrency
currencies get <code>                                             getCurrency
currencies get-default                                            getDefaultCurrency
currencies get-primary                                            getPrimaryCurrency
currencies list                                                   listCurrency
currencies list-account <code>                                    listAccountByCurrency
currencies list-available-budget <code>                           listAvailableBudgetByCurrency
currencies list-bill <code>                                       listBillByCurrency
currencies list-budget-limit <code>                               listBudgetLimitByCurrency
currencies list-exchange-rates <code>                             listExchangeRatesByCurrency
currencies list-recurrence <code>                                 listRecurrenceByCurrency
currencies list-rule <code>                                       listRuleByCurrency
currencies list-transaction <code>                                listTransactionByCurrency
currencies set-primary <code>                                     primaryCurrency                           override
currencies store                                                  storeCurrency
currencies update <code>                                          updateCurrency
data bulk-update-transactions                                     bulkUpdateTransactions
data destroy                                                      destroyData
data export-accounts                                              exportAccounts
data export-bills                                                 exportBills
data export-budgets                                               exportBudgets
data export-categories                                            exportCategories
data export-piggies                                               exportPiggies
data export-recurring                                             exportRecurring
data export-rules                                                 exportRules
data export-subscriptions                                         exportSubscriptions
data export-tags                                                  exportTags
data export-transactions                                          exportTransactions
data purge                                                        purgeData
exchange-rates delete <id>                                        deleteSpecificCurrencyExchangeRate        override
exchange-rates delete-on-date <from> <to> <date>                  deleteSpecificCurrencyExchangeRateOnDate  override
exchange-rates delete-pair <from> <to>                            deleteSpecificCurrencyExchangeRates       override
exchange-rates get <id>                                           listSpecificCurrencyExchangeRate          override
exchange-rates get-on-date <from> <to> <date>                     listSpecificCurrencyExchangeRateOnDate    override
exchange-rates list                                               listCurrencyExchangeRates
exchange-rates list-pair <from> <to>                              listSpecificCurrencyExchangeRates         override
exchange-rates store                                              storeCurrencyExchangeRate
exchange-rates store-by-date <date>                               storeCurrencyExchangeRatesByDate
exchange-rates store-by-pair <from> <to>                          storeCurrencyExchangeRatesByPair
exchange-rates update <id>                                        updateCurrencyExchangeRate
exchange-rates update-on-date <from> <to> <date>                  updateCurrencyExchangeRateByDate          override
insight expense-asset                                             insightExpenseAsset
insight expense-bill                                              insightExpenseBill
insight expense-budget                                            insightExpenseBudget
insight expense-category                                          insightExpenseCategory
insight expense-expense                                           insightExpenseExpense
insight expense-no-bill                                           insightExpenseNoBill
insight expense-no-budget                                         insightExpenseNoBudget
insight expense-no-category                                       insightExpenseNoCategory
insight expense-no-subscription                                   insightExpenseNoSubscription              overlay
insight expense-no-tag                                            insightExpenseNoTag
insight expense-subscription                                      insightExpenseSubscription                overlay
insight expense-tag                                               insightExpenseTag
insight expense-total                                             insightExpenseTotal
insight income-asset                                              insightIncomeAsset
insight income-category                                           insightIncomeCategory
insight income-no-category                                        insightIncomeNoCategory
insight income-no-tag                                             insightIncomeNoTag
insight income-revenue                                            insightIncomeRevenue
insight income-tag                                                insightIncomeTag
insight income-total                                              insightIncomeTotal
insight transfer-asset                                            insightTransfers                          override
insight transfer-category                                         insightTransferCategory
insight transfer-no-category                                      insightTransferNoCategory
insight transfer-no-tag                                           insightTransferNoTag
insight transfer-tag                                              insightTransferTag
insight transfer-total                                            insightTransferTotal
link-types delete <id>                                            deleteLinkType
link-types get <id>                                               getLinkType
link-types list                                                   listLinkType
link-types list-transaction <id>                                  listTransactionByLinkType
link-types store                                                  storeLinkType
link-types update <id>                                            updateLinkType
notifications test <channel>                                      testNotification                          overlay
object-groups delete <id>                                         deleteObjectGroup
object-groups get <id>                                            getObjectGroup
object-groups list                                                listObjectGroups
object-groups list-bill <id>                                      listBillByObjectGroup
object-groups list-piggy-bank <id>                                listPiggyBankByObjectGroup
object-groups update <id>                                         updateObjectGroup
piggy-banks delete <id>                                           deletePiggyBank
piggy-banks get <id>                                              getPiggyBank
piggy-banks list                                                  listPiggyBank
piggy-banks list-account <id>                                     listAccountByPiggyBank
piggy-banks list-attachment <id>                                  listAttachmentByPiggyBank
piggy-banks list-event <id>                                       listEventByPiggyBank
piggy-banks store                                                 storePiggyBank
piggy-banks update <id>                                           updatePiggyBank
preferences get <name>                                            getPreference
preferences list                                                  listPreference
preferences store                                                 storePreference
preferences update <name>                                         updatePreference
preferences-list get <preferenceList>                             getPreferenceList                         overlay
recurrences delete <id>                                           deleteRecurrence
recurrences get <id>                                              getRecurrence
recurrences list                                                  listRecurrence
recurrences list-transaction <id>                                 listTransactionByRecurrence
recurrences store                                                 storeRecurrence
recurrences trigger <id>                                          triggerRecurrenceRecurrence
recurrences update <id>                                           updateRecurrence
release-notes get <version>                                       getReleaseNotes
rule-groups delete <id>                                           deleteRuleGroup
rule-groups fire <id>                                             fireRuleGroup
rule-groups get <id>                                              getRuleGroup
rule-groups list                                                  listRuleGroup
rule-groups list-rule <id>                                        listRuleByGroup
rule-groups store                                                 storeRuleGroup
rule-groups test <id>                                             testRuleGroup
rule-groups update <id>                                           updateRuleGroup
rules delete <id>                                                 deleteRule
rules fire <id>                                                   fireRule
rules get <id>                                                    getRule
rules list                                                        listRule
rules store                                                       storeRule
rules test <id>                                                   testRule
rules update <id>                                                 updateRule
rules validate-action-expression                                  validateActionExpression
search accounts                                                   searchAccounts
search count-transactions                                         countTransactions
search transactions                                               searchTransactions
subscriptions delete <id>                                         deleteSubscription
subscriptions get <id>                                            getSubscription
subscriptions list                                                listSubscription
subscriptions list-attachment <id>                                listAttachmentBySubscription
subscriptions list-rule <id>                                      listRuleBySubscription
subscriptions list-transaction <id>                               listTransactionBySubscription
subscriptions store                                               storeSubscription
subscriptions update <id>                                         updateSubscription
summary get-basic                                                 getBasicSummary
tags delete <tag>                                                 deleteTag
tags get <tag>                                                    getTag
tags list                                                         listTag
tags list-attachment <tag>                                        listAttachmentByTag
tags list-transaction <tag>                                       listTransactionByTag
tags store                                                        storeTag
tags update <tag>                                                 updateTag
transaction-journals delete <id>                                  deleteTransactionJournal
transaction-journals get-transaction <id>                         getTransactionByJournal
transaction-journals list-links <id>                              listLinksByJournal
transaction-links delete <id>                                     deleteTransactionLink
transaction-links get <id>                                        getTransactionLink
transaction-links list                                            listTransactionLink
transaction-links store                                           storeTransactionLink
transaction-links update <id>                                     updateTransactionLink
transactions delete <id>                                          deleteTransaction
transactions get <id>                                             getTransaction
transactions list                                                 listTransaction
transactions list-attachment <id>                                 listAttachmentByTransaction
transactions list-event <id>                                      listEventByTransaction
transactions store                                                storeTransaction
transactions update <id>                                          updateTransaction
user-groups get <id>                                              getUserGroup
user-groups list                                                  listUserGroups
user-groups update <id>                                           updateUserGroup
users delete <id>                                                 deleteUser
users get <id>                                                    getUser
users list                                                        listUser
users store                                                       storeUser
users update <id>                                                 updateUser
webhooks delete <id>                                              deleteWebhook
webhooks delete-message <id> <messageId>                          deleteWebhookMessage
webhooks delete-message-attempt <id> <messageId> <attemptId>      deleteWebhookMessageAttempt
webhooks get <id>                                                 getWebhook
webhooks get-message-attempts <id> <messageId>                    getWebhookMessageAttempts
webhooks get-messages <id>                                        getWebhookMessages
webhooks get-single-message <id> <messageId>                      getSingleWebhookMessage
webhooks get-single-message-attempt <id> <messageId> <attemptId>  getSingleWebhookMessageAttempt
webhooks list                                                     listWebhook
webhooks store                                                    storeWebhook
webhooks submit <id>                                              submitWebhook
webhooks trigger-transaction <id> <transactionId>                 triggerTransactionWebhook
webhooks update <id>                                              updateWebhook
```
