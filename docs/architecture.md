# Architecture

How the code of `ff3` is structured, why it is built this way, and how to extend it. [Development](development.md)
covers building and testing.

## Request flow

`echo '{"name": "Food"}' | ff3 categories store` passes these steps after the
[start of the program](#compose-and-settings):

```mermaid
sequenceDiagram
    participant H as handler
    participant D as domain
    participant A as adapter/firefly
    participant F as Firefly III
    H->>D: Allow: read-only mode
    H->>D: Check: address and token
    D->>A: Check
    H->>D: Validate: every input
    D->>A: Validate
    H->>D: Call
    D->>A: Call
    A->>F: POST /api/v1/categories
    F-->>A: 200, JSON
    A-->>H: result: kind and body
    H->>H: JSON to standard output
```

With `--dry-run`, the handler leaves out `Allow`, `Check` and `Call` and prints the request after `Validate`. With
`--all`, it uses `CallAll` in place of `Call`, see [All pages](#all-pages). A command of the group `tools` takes
[another way](#adding-a-command-to-the-group-tools).

An error goes back the same way to `cmd/ff3`, which turns it into the exit code.

## Layers

`ff3` has a hexagonal layout. The core (`internal/domain`) uses interfaces (`internal/port`). Handlers call it from the
command line, and adapters connect it to Firefly III, the keychain and the config file.

| Package | Task | Does not know |
| --- | --- | --- |
| `cmd/ff3` | Reads the process environment, handles signals, turns an error into an exit code | Commands, settings |
| `cmd/internal/compose` | Loads the settings, creates all components and connects them | What an operation does |
| `internal/cli` | Selects the command, prints the help, opens inputs, asks questions in the terminal; holds commands without a domain service, such as `version` | Firefly III |
| `internal/handler` | Names the commands, runs them, checks the text of JSON input, writes output and error texts | HTTP, the generated types |
| `internal/domain` | Refuses changes in read-only mode, combines calls for the group `tools`, passes calls to the port; decides for `init` in which order to save | Command line, HTTP |
| `internal/port` | Defines the interfaces: `FireflyAPI`, `Keychain`, `ConfigWriter` and `ConnectionTester`; the kinds of results and of errors | Status codes, content types, headers |
| `internal/adapter/firefly` | Checks values and bodies against the API, sends requests, joins the pages of a list, turns answers into results or errors | Command names, exit codes, flags, environment variables |
| `internal/adapter/keychain` | Reads and stores one token per address in the keychain of the system, with a time limit | Where the address comes from |
| `internal/adapter/configwriter` | Finds the config file for `init`, and replaces it in one step. The settings are read in `config` | YAML, the names of the settings |
| `internal/adapter/firefly/client` | Generated code only: client, models and table of operations | |

- The business logic is in Firefly III. `internal/domain` adds the [read-only mode](reference.md#read-only-mode) and the
  rules of the commands that combine several operations, such as `LinkTransactions`. The service reaches the port only
  through `guardedAPI` (`firefly_guard.go`), which refuses the change, so that no command can bypass the rule. A method
  of the port that can change something needs a method of `guardedAPI`; two tests fail without it. `Allow` gives the
  same answer before a handler reads any input. An operation that the domain does not know as reading is refused.
- `Validate` of the port does everything that `Call` does except sending, so also except the
  [lookup of IDs](#ids-in-reports). The handler needs it to check all inputs
  before the first request, and a dry run ends there.
- The adapter marks every operation that changes something (`Changes`): all but the GET requests, and two GET requests
  that make the server act, `getCron` and `testNotification`. Exactly these have `--dry-run` and are refused in
  read-only mode. Check a new GET operation: if it acts, add it to `changes` in `meta.go` and to `TestSafetyFlags`.
- An answer crosses the port as a kind of result or a kind of error, never as a status code. A new kind of error needs a
  sentinel in `internal/port/firefly_errors.go`, a case in `statusKind` (`outcome.go` of the adapter) and a word in
  `answerKind` (`firefly_errors.go` of the handler).

### Layer rules

`make lint` checks the imports between the layers. The `depguard` rules in `.golangci.yaml` list what each layer must
not import, with the reason. The idea behind them:

- Dependencies point to the port: handler to domain to port, and adapter to port. Handlers and adapters do not know each
  other; only compose sees both.
- The port holds definitions only: interfaces, types, constants and errors. The only functions are the methods of the
  error types. The linter checks imports, not this; `TestNoLogic` in `internal/port` does.
- Validation of the input as such belongs in the handler. What depends on the API belongs in the adapter. No linter
  checks this.
- The domain has an allow list (`domain-allow`): the standard library and `internal/port`. A library that the domain
  needs is added there, after asking. A second rule (`domain`) also covers its tests and takes `net/http` and
  `database/sql` out of the standard library.
- No package below `internal` takes settings from flags, environment variables or the config file. `flag` is forbidden
  in all layers, and only `cmd/ff3/main.go` may read the process environment. `internal/adapter/configwriter` changes the
  config file for `init`, but the function that knows its keys comes from compose (`config.EditConnection`). Adapters
  may parse YAML, because it can be the format of an external system.
- Packages below `cmd/internal` can only be imported from below `cmd`. The Go compiler enforces this.

## Compose and settings

This structure comes from the Go template that this repository is derived from. Its principle: every setting is declared
once, in `config/internal`, and resolved once, at the start. Components get plain structs. A setting can name the place
of a value: with the word `keychain`, the token is in the keychain. Compose fetches it through `port.Keychain` before it
creates the components.

`cmd/internal/compose` is the only package that creates components and connects them. Every other package receives what
it needs as a parameter.

| File | Content |
| --- | --- |
| `run.go` | `RunCLI`: the order of the start. It gets everything that belongs to the process as a parameter, so tests run the whole program without a process |
| `factories.go` | One factory per component. It copies the settings of the component from the configuration into its `Options` struct |
| `config/internal/` | The declaration of every setting: `const.go` the default, `env.go` the environment variable, `flags.go` the flag and its help text, `file.go` the key in the config file |
| `config/model.go` | `CLIConfig`, the configuration that the factories receive |
| `config/effective.go` | `LoadCLI`: finds the value of each setting |
| `config/token.go` | `LoadToken`: gets a token that is in the keychain |
| `config/operation.go` | `LoadOperation`: parses the verb, flags and arguments of a Firefly III command |
| `config/parse.go` | The flags at the start of a list of arguments, for `LoadCLI` and `LoadOperation` |
| `config/path.go` | Finds the config file: the named one, or the one in the default place |
| `config/edit.go` | `EditConnection`: puts another address and token into the text of a config file, for `init` |
| `config/init.go` | What `init` needs besides the settings: its flag, and the path of a file that need not exist |
| `config/usage.go` | The flags and verbs in the help |

`RunCLI` is the best place to start reading. It starts the program in this order:

1. `config.LoadCLI` resolves the settings and splits off the command name. A flag wins over the environment variable,
   the environment variable over the config file, and the file over the default.
2. `RunCLI` takes the list of operations from the adapter, because the flags of the commands depend on it. The list
   needs no settings, so the command line is parsed before the token is fetched. `config.LoadOperation` parses it.
3. For a command of Firefly III, `config.LoadToken` fetches a [token in the keychain](#token-in-the-keychain).
4. The factories create the logger, the adapters and the domain service. None of them opens anything.
5. `CLICommands` creates the commands, and the dispatcher of `internal/cli` runs the selected one.

Because settings are resolved only here, one place decides which source wins, and a component cannot depend on a flag or
a variable that its constructor does not show. Tests pass a struct instead of changing the environment.

The adapter is always created, also for `ff3 version`, which needs no server. Its constructor therefore cannot fail;
`Check` reports a missing address or token when a command needs them. A factory of a component that can fail returns an
error. An adapter that holds a resource is closed by `RunCLI`, which created it.

The flags of an operation are not settings. They have no environment variable and no key in the config file, because a
forgotten `FIREFLY_LIMIT` would silently change every request.

### Token in the keychain

The config file, `FIREFLY_TOKEN` or `--token` can hold the word `keychain` in place of a token, see the
[reference](reference.md#keychain). `config.LoadToken` fetches the token before the Firefly III adapter is created. The
transport of its HTTP client then sets the token as a constant, so no request can fail or wait because of the keychain.

- `RunCLI` fetches it for every command of Firefly III, also for one that sends nothing in the end, such as a dry run:
  compose decides nothing about a command. `init` is no such command. It has to work without a token, and asks the
  keychain through `domain.Setup`.
- `config/token.go` also says in the error what to do, because the error is about a setting.
- `go-keyring` has no time limit and cannot be interrupted, so the adapter calls it in a goroutine and stops waiting
  after a minute (`patience`) or when the context ends. On Linux without a D-Bus session, the library would start a bus
  that goes on running after `ff3`; the adapter then does not call it.

## Setting up a connection

`ff3 init` asks for address and token, tests them and saves them. The [reference](reference.md#set-up) shows the
dialogue.

| Part | Place |
| --- | --- |
| Questions, texts, and what follows an answer | `init.go`, `init_address.go` and `init_save.go` in `internal/handler` |
| Reading a line, yes or no, or hidden input from the terminal | `Prompt` in `internal/cli` |
| The order of saving | `Setup` in `internal/domain/setup.go` |
| The requests of the tests | `Tester` in `internal/adapter/firefly/tester.go` |

### Testing the address

`Probe` sends a request without a token. The token is sent only if the server refuses that request with the message of
Firefly III for a missing login. `Setup.Connect` probes again itself, right before it sends the token. That keeps the
token from a mistyped address and from a login page. A server that imitates the message passes, so the complete address
is shown above the question for the token.

### Order of saving

`init` calls `ConfigWriter.Find` before the first question. It reads the file and tries the change in memory, so a file
that `init` cannot change, for example because of an alias to `url` or `token`, ends it at once with exit code 2.

When the connection is tested, the token goes into the keychain before the config file changes:

```mermaid
sequenceDiagram
    participant S as domain.Setup
    participant K as adapter/keychain
    participant C as adapter/configwriter
    S->>C: Save
    C->>C: read, edit and check the file, write a temporary one
    C->>S: beforeReplace
    S->>K: Token: is there another one?
    Note over S: ask before replacing it
    S->>K: Store, which reads the token back
    S-->>C: no error
    C->>C: rename the temporary file
```

In the other order, a failure of the keychain would leave a file that refers to a token that is not there. This way, the
old file stays valid until the last step, and a problem with the file, such as a directory without write permission,
comes before a dialog of the keychain. Only a token that the user keeps with `keep` is read earlier, for the test.

The adapter reads the token back because some keyrings on Linux report success after the user has refused to save.

| `init` ends | Keychain | Config file |
| --- | --- | --- |
| Before `Store`, or because the keychain refuses the token | Unchanged | Unchanged; its directory may be new |
| During `Store`, by the time limit or a signal, or because the token is not there afterwards | May have the token, or get it later (`port.ErrMaybeStored`) | Unchanged |
| Because the renaming in `SaveInKeychain` fails | Has the token | Unchanged |
| Because it is killed | Any of these | The old or the new one, never a part; a file `.ff3-*.tmp` can be left next to it |

A temporary file that cannot be removed is named in the error (`port.LeftFileError`). If it can contain the token,
`SaveInFile` adds `domain.ErrTokenInFile`. The port and the domain only state facts; what the user can do about them is
written in the handler.

The keychain is not rolled back: removing the entry could fail in the same way, and could remove a token that the old
file uses. If the keychain fails and the user agrees, `SaveInFile` writes the token into the file. After
`port.ErrMaybeStored`, the token can be in both places then, so every message at the end names the entry.

### Reading from the terminal

- `Prompt` reads a line one byte at a time. A buffer would take what is typed ahead for the next question.
- The hidden input uses the raw mode of the terminal and not `term.ReadPassword`: without raw mode, macOS limits a line
  to 1024 bytes, and a token is longer. In raw mode, Ctrl-C arrives as a character and not as a signal.
- A read from a terminal cannot be stopped, so every question also waits for the context. The mode of the terminal is
  restored before the hidden input returns.
- A line break inside a pasted token must not end the hidden input. The rest would go to the next question: it would be
  shown, could be taken for an address and looked up in the DNS, or could answer a question with yes. So `secret.go`
  asks the terminal to mark pasted text (bracketed paste), and only Enter outside of it ends the input.
- Without marks, a line break in the text looks like Enter. The user then types a random code that is shown after the
  first line, so the pasted text cannot contain it. What arrives before the code is swallowed and not shown. Typed text
  has no marks either, so whoever types the token or `keep` is asked for the code too.
- An empty line is never an answer, because the rest of a pasted text can follow it. That is why the current token needs
  the word `keep` and not only Enter.
- A text of several lines is never used, not even its first line; the question comes again.

## Generated code

`make generate` runs oapi-codegen twice on `api/firefly-iii/v1.yaml`, the API description of Firefly III, with the
corrections of `overlay.yaml` applied. One run cannot do both, because the second one replaces the template of the
client:

| Output in `internal/adapter/firefly/client` | Configuration in `api/firefly-iii` | Content |
| --- | --- | --- |
| `api.gen.go` | `client.yaml`, `constants.tmpl` | Models, parameters, a client with one method per operation |
| `operations.gen.go` | `operations.yaml`, `operations.tmpl` | The table of operations: `Bindings()` |

`Bindings()` returns a constructor per operation. It creates typed variables for path arguments, query parameters and
body, and a function that passes them to the client. It also describes the fields of the JSON body, for the
[example in the help](#batch). `binding.go` in the adapter fills these variables by reflection, one implementation for
all operations. The table contains no logic, and `TestNoLogic` of that package fails if the template adds some.

The API description is not read at run time, so the types are checked when `ff3` is built.

- UUIDs, e-mail addresses and embedded JSON are plain strings, because `ff3` does
  [not check formats](#checks-before-sending). Dates are strings of the type `Date`, by which the checks of dates
  find them.
- The client that parses answers is not generated, because answers are passed on unread. The template that takes its
  place, `no-client-with-responses.tmpl`, must contain text: an empty one does not replace the built-in template.
- `constants.tmpl` is the template of oapi-codegen for enums with one more method, `Values`, because the generated
  `Valid` cannot name the allowed values. Compare it with upstream when you upgrade oapi-codegen; the command is in
  `client.yaml`.
- The generated models stay in the adapter. In the port they would tie the domain to the API. Plain types, such as
  `Link`, may cross the port.

## Names

`FireflySpecs` in `internal/handler/firefly_names.go` derives the names of all commands from the API description:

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

`groupAliases` holds the other words that operation IDs use for a group, such as `ac` or `group` in the last two rows.

`FireflyVerbOverrides` sets a verb by hand where two names would collide or one would mislead: `primaryCurrency` sets
the primary currency, so it is `set-primary`. An override is also the way to keep the name of a command when upstream
renames its operation. Other irregular names of the API are kept.

`confirmedOperations`, next to it, lists the operations that need `--yes`: `destroyData`, `purgeData` and `deleteUser`.
An operation belongs there if one call can delete everything of a kind or of a user. Adding one breaks the scripts that
use it.

`cmd/internal/compose/testdata/commands.golden` lists every command of the API with its flags and route. `TestGolden`
compares it, so a new API description cannot rename a command unnoticed.

## Checks before sending

What Firefly III would misunderstand or silently ignore is refused with exit code 2. What it reports itself is left to
the server.

`LoadOperation` checks the command line first and reports the first mistake in this order: unknown verb, flag syntax,
`--print-fields` with other arguments, a flag given twice, a flag inside an argument or a value, `--batch` where it is
not supported, flags that exclude each other, arguments, required flags, a missing `--yes`. The flag package stops at
the first argument, so `LoadOperation` calls it once for the flags in front of each one (`parse.go`). It also knows the
global flags there, only to refuse them: `accounts get 1 --token ...` has to fail before the token counts as an
argument, which an error message would show. A flag does not take the name of a switch or a global flag for its value:
`recurrences trigger 1 --date --dry-run`, with a forgotten date, would send the request. An argument with such a name
behind white space, as in `"1 --dry-run"`, is refused for the same reason. So is a value of a flag with such a name
anywhere in it, as in `--query "--dry-run {}"`, but only if the operation changes something: a search can look for any
text, except for one that begins with such a name and `=`, as in `search transactions --query "--url=x foo"`. Behind
`=`, no value is searched for flags.

The handler goes on with the read-only mode, and after it the address and the token. It reads no input before that. A
dry run skips these two steps, and `--yes`. The dry run of a command of the group `tools` reads from the server, so it
checks address and token.

For each input, the handler first checks the text of the JSON (`firefly_json.go`, `firefly_duplicates.go`):

| Refused | Reason |
| --- | --- |
| Bytes that are not UTF-8, a byte order mark at the start, half of a surrogate pair such as `\ud800` | PHP cannot read such a body: the server takes it as empty and can report success |
| No value, a syntax error, more than one value | A body is exactly one JSON value |
| Duplicate fields, at every level | The server applies only the last one |

- In a batch, the whole line is checked before it is decoded. Go would put U+FFFD in place of what is not readable in the
  path and query. Duplicates are refused in the envelope, in `path` and `query`, and at every level of the body.
- The text of an upload is not checked.

Then the adapter checks what depends on the API (`binding.go`, `body.go`):

| Part | Refused | Reason |
| --- | --- | --- |
| Path, an ID | Anything but a number from 1 to 2147483646 in digits | The server reads only the number at the start, so `accounts delete "1 x"` would delete the account 1. It reads a larger number as 2147483646, except for users |
| Path, anything else | Empty, `.` and `..` | `tags/..` would be the list of tags |
| Query names | Unknown; required and missing | In a batch the names come from the user |
| Query values | Empty or only spaces; the wrong type; not in the enum | The server drops an empty filter and returns everything |
| Query values and body fields with [the name of an ID](firefly-iii-api.md#ids) | Anything but digits, and more than 64 bits; in the query also 0 | The server reads `1e1` as 10 and `abc` as no ID: a transaction gets another account or loses its budget, and a filter is dropped |
| Path and query values with the format `date` | Anything but an existing day `YYYY-MM-DD` | The server ignores some other values and reads some as another day: `exchange-rates delete-on-date` with `2026-01-0x` would delete the rate of 2025-12-31 |
| Body fields | Unknown | The server ignores them: with `nmae` for `name`, an update would report success and change nothing |
| Body fields and keys of a map with the format `date` or `date-time` | A day `YYYY-MM-DD` that does not exist, with or without a time | The server would book a transaction of 2026-13-01 on today |
| Body fields | Missing, if the overlay lists them under `x-ff3-required` | Their values are lost without an error: an update of a user without `role` removes the role |

A body must also have the right types and values from the enums. The error for a value outside an enum lists the
allowed values.

- `null` passes in every field below the top, and an ID in a body can be `""` or 0: these remove a link. The server
  decides whether it accepts them. The exception is a field called `id`, the ID of the object itself: with `""` or
  `null`, the server deletes the transaction of a recurrence. 0 adds a new one.
- The bytes of the input are sent unchanged. Encoding the checked value again would lose an explicit `null`.
- `--print-fields` uses the same Go types as the body check, so a field that is printed is also accepted. The adapter
  describes the fields as data (`shape.go`, `FireflyField` in the port), and the handler makes the output from it
  (`firefly_fields.go`).
- A field is marked as required if the overlay lists it under `x-ff3-required`. In a `POST`, so are the fields that the
  API description requires, unless they are nullable, read-only or write-only, because the generator writes these as
  optional. An update sends only what changes, so the description does not count there. `sometimesRequired` lists the
  fields that have no mark although the description requires them, see
  [Required fields](firefly-iii-api.md#required-fields). The body check enforces only the fields of the overlay.
- All JSON inputs are checked before the first one is sent, so a mistake in the third file does not leave two objects
  behind. An upload is streamed; only its first bytes are read before the request starts.

Not checked:

- The `required` lists of the API description, because [several are wrong](firefly-iii-api.md#required-fields).
- Formats. Firefly III accepts more than its description says, for example `2026-07-01` in a field of the format
  `date-time`, and decoding into a Go time would refuse it.
- Dates in bodies, except for a day that does not exist. A body can hold a time, and `update` has to take the dates that
  `get` prints. Some fields also take `tomorrow`, and only PHP can tell which text it cannot read.
- Dates in the text of a search or of a rule trigger. Only the server knows which part of the text is a date.
- Operators in the query of `search transactions`. One that the server ignores only gives a warning, because a newer
  server can know more of them. To find them, `search.go` cleans and splits a copy of the query as the server does.
  `tools edit-transactions` refuses such a query, because it changes what the search finds.
- Whether an ID exists. The server reports most unknown ones, [but not all](known-limits.md#answers-that-mislead). The
  IDs in reports are the exception, see below.
- Whether a tag or preference has the name in the path. Without it, the server reads the number at the start as an ID,
  see [Known limits](known-limits.md#commands-that-can-lose-data).
- Path values against their enum. The server knows names that the description lacks, for example
  `configuration.enable_exchange_rates` for `configuration get-single`.

### IDs in reports

Firefly III ignores wrong IDs in the [filters of a report](reference.md#ids-in-reports). `report.go` of the adapter looks
them up before it sends the report. `send` calls it, so a single call and every line of a batch pass it. Which
operations are reports follows from the path `/v1/insight/`, plus the export of transactions; which parameters are
looked up follows from their names.

- A wrong ID gives an `InvalidRequestError`, which also matches `ErrNotFound` if the entry does not exist. The exit code
  is 1 and not 2, because requests were sent.
- Nothing is remembered between the lines of a batch: an entry can be deleted while the batch runs.

## Connection

`api.go` of the adapter builds the HTTP client and the headers.

- Redirects are not followed, because the token could go to another host.
- The [timeout](reference.md#timeout) limits each pause and not the whole call, because that would break long downloads.
- `Accept` always contains `application/json`. Otherwise Firefly III answers errors with a redirect to a web page.
- Every POST and PUT has a `Content-Type`, even without a body. Firefly III answers 415 without it.

The first signal cancels the context of the call, which lives until the output is written. A second signal ends the
process at once.

## Errors

`outcome.go` of the adapter turns the status and the content type of an answer into a result or an error of the port.
The handler turns that into output, and `cmd/internal/exitcode` into the exit code. The
[reference](reference.md#error-messages) lists the messages.

- The kind of a result comes from the answer and not from the API description. A 2xx answer of a type that the operation
  does not declare is an error, because it usually comes from another server, such as a login page in front of Firefly
  III.
- If the answer of the server is cut off or is not valid JSON, `ff3` prints nothing and reports an error, instead of
  passing broken output to the next program. For this, the handler holds a JSON answer in memory, up to 64 MiB, before
  it prints it. Binary answers are copied to the output as they arrive.
- "check the access token" appears only if the message of a 401 is exactly `Unauthenticated.`. Other messages with that
  status are about rights. If the command has an argument, the hint names it too, because Firefly III gives the same
  answer to a webhook ID that does not exist and to a wrong cron token.
- Exit code 2 belongs to `apperror.ErrUsage` and the errors below it. Only the main asks for exit codes.
- Failed requests are not repeated. After a broken connection nobody knows whether a booking was made.

## All pages

`CallAll` in `internal/adapter/firefly/pages.go` requests one page after the other, each as `Call` does, and joins them.
The guard of the domain asks for the operation before the first page, so the read-only mode covers it.

- An operation has `--all` if it has the parameter `page` and `data` in its answer is an array (`List` in the generated
  table, `paged` in `meta.go` of the adapter). Nobody maintains a list of them.
- The entries keep their bytes. Only a transaction whose splits are on several pages is put together, and
  `meta.pagination` describes the joined list.
- Firefly III divides transactions into pages by split, by transaction or by row of its database query, depending on the
  search. In the last case a split with three tags has three rows and can be on several pages, so a repeated split is
  left out. A changed list can look the same, so `confirm` requests the page before once more and compares the splits.
  The comment of `CallAll` says which changes stay unnoticed.
- The warning about a cut-off list (`warnCutOff` in the handler) uses only the numbers in `meta.pagination`. It comes
  after the answer is printed, so it does not delay the output. It reads the text of the answer once more, but does not
  copy the entries.
- If the pages do not fit together, there is no result: a list with a gap would look complete. An empty page is such a
  gap unless the whole list is empty. In every list but transactions, `total` counts the entries, so their number has
  to fit it too (`miscounted`).
- All pages together may have 64 MiB, like a single answer. The joined document is built next to the pages, so the
  program needs up to ten times the size of the list.

## Batch

The [reference](reference.md#batch-input) describes the format. `firefly_batch.go` reads a line, checks it, sends it and
writes the result before it reads the next line.

- Each line is checked just before it is sent, not all of them first. So the input needs no limit, and a program can
  read a result before it writes the next line.
- A failed line does not stop the batch, because lines are independent and every line has a result to act on.
- `unknown` stands for every transport error, also for a refused connection, where nothing was sent. The adapter does
  not tell these cases apart, and the safe reading is that the change may have been made.
- An interrupted batch fails even if every line so far is `ok`: the end of the input does not show that it was
  complete.
- Requests are sent one at a time, so the last result shows how far the batch came.

The help shows an example line for every command with `--batch`. Nobody maintains these lines: `example.go` of the adapter
takes the values from the enums, formats and examples of the API description, and `firefly_example.go` of the handler
puts the line together. `TestBatchExamples` runs each line through its command. If the command changes something, the
arguments and the IDs in the body are placeholders that name no object, such as `<tag>` and the ID 999999999, so that a
copied line does not change a real one.

A line must also do no harm that its command does not announce, if somebody replaces only its ID: a `delete` deletes that
object, and an update overwrites at most a name, as in `accounts update`, or a preference. `ff3` therefore refuses some
lines until the other placeholders are replaced too: a kind of data to delete, a date in the path, and a date or an
account in the query of a command that changes something, such as `recurrences trigger` and `rules fire`.
`refusedExamples` in the test lists these lines. In a command with arguments, the values in the body are placeholders
too, such as `<rate>`: Firefly III refuses it as a rate, but takes `<name>` as a new name. Two values are set by hand: the name in `preferences store`, because the command replaces a
preference that has the name already, and `null` in `configuration set`, because Firefly III reads any text there as
`false` or 0.

## Secrets

There are two: the access token, and the cron token, which is an argument of `cron get`. Neither may appear on standard
error or in the output of a dry run.

- `ff3 init` shows nothing of what is typed or pasted as the token, also if it has
  [line breaks](#reading-from-the-terminal). Its errors repeat neither an argument nor a refused address,
  because either can be a token in the wrong place.
- On macOS, `go-keyring` runs `/usr/bin/security` and passes the token through stdin, so it is not in the process list.
  The address is, so `accountName` in the keychain adapter leaves out a user name and password in it.
- A new config file has the mode 0600 from the start, also the temporary one.
- Log lines and transport errors contain the route from the API description, such as `/v1/cron/{cliToken}`, and not
  the real URL. They also leave out content types, which a server can fill with anything.
- The description of an operation gives a secret argument a mask (`argMask` in `redact.go`). A dry run prints the mask
  and not the value.
- `redact.go` replaces both tokens in error answers and transport errors, in case a server sends the request back. It
  works on decoded text, because JSON can write the same token in several ways.
- `net/http` writes some messages to the standard logger and quotes the server there. `cmd/ff3/main.go` therefore
  silences that logger before anything else. The log of `ff3` uses `slog` and is not affected.
- Usage errors, and the error for a file that cannot be read, show an argument or a value that begins with a dash only up
  to its first `=` or white space, so neither `--token=...` nor `"--token ..."` in the wrong place prints the token. They
  do not show the value of a switch such as `--dry-run`, `--read-only` or `--short` either.

Not covered, besides the limits of the [keychain](reference.md#keychain) itself:

- A token is printed as it was typed if the argument or the value of a flag around it does not begin with a dash, for
  example that of `accounts "get --token ..."` or `accounts list --limit "5 --token ..."`. The name of a config file that
  cannot be read is always printed in full, and so is a wrong `<date>` behind `--`, as in
  `exchange-rates get-on-date EUR USD -- "--token ..."`.
- A successful answer is printed as received, also if a server puts the token into it.
- If the connection breaks in the middle of a token that is sent back, the first part of it can appear.
- What is typed or pasted before `ff3 init` asks for the token is visible, because the terminal still shows the input.
  It can also answer an earlier question.
- If `ff3 init` is killed while it saves the token in the config file, or cannot remove the temporary file, that file
  stays with the token in it. Only in the second case does an error name it.
- On Linux, the token crosses the session bus unencrypted: `go-keyring` opens a session of the type `plain`.

## Extending ff3

### Adding a global setting

A setting has a flag, an environment variable, a key in the config file and a default. The steps use an invented
example, `--user-agent`. The paths are relative to `cmd/internal/compose`:

1. `config/internal/const.go`, the default:

   ```go
   DefaultUserAgent = "ff3"
   ```

2. `config/internal/env.go`, the environment variable. Its name is `FIREFLY_` and the flag in capitals, written out so
   that a search finds it:

   ```go
   EnvUserAgent = "FIREFLY_USER_AGENT"
   ```

3. `config/internal/flags.go`, the flag, and a line in `RegisterCLI`:

   ```go
   // UserAgent is the name that ff3 gives itself in requests.
   func UserAgent() Setting[string] {
       return Setting[string]{"user-agent", EnvUserAgent, "User-Agent header of the requests", DefaultUserAgent}
   }
   ```

   ```go
   Define(s, UserAgent())
   ```

4. `config/internal/file.go`, a pointer field in `File`. The key is the name of the flag:

   ```go
   UserAgent *string `yaml:"user-agent"`
   ```

5. `config/model.go`, a field in the struct of the component, here `Firefly`:

   ```go
   UserAgent string
   ```

6. `config/effective.go`, a line in `LoadCLI`:

   ```go
   get(l, &cfg.Firefly.UserAgent, file.UserAgent, internal.UserAgent())
   ```

7. `factories.go`, the value for the component. Here the `Options` struct of the adapter gets a field `UserAgent` too:

   ```go
   return firefly.New(logger, firefly.Options{
       URL: cfg.URL, Token: cfg.Token, Timeout: cfg.Timeout, UserAgent: cfg.UserAgent,
   })
   ```

8. A case in `factories_test.go` that the value reaches the component. Only this test notices a value that step 7 has
   forgotten:

   ```go
   func (s *FactorySuite) TestUserAgent() {
       var got string
       server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
           got = r.UserAgent()
       }))
       defer server.Close()
       cfg := config.Firefly{URL: server.URL, Token: "t", UserAgent: "x"}

       _, err := compose.FireflyAdapter(slog.New(slog.DiscardHandler), cfg).Call(s.T().Context(),
           port.FireflyRequest{OperationID: "getAbout"})

       s.Require().NoError(err)
       s.Equal("x", got)
   }
   ```

9. The other tests:
   - `config/effective_test.go`: a case in the table `global` of `TestEverySettingThroughEverySource`, with a value that
     is not the default. A default other than the zero value also goes into `TestDefaults`.

     ```go
     "user-agent": {"user-agent", "x", func(c config.CLIConfig) any { return c.Firefly.UserAgent }, "x"},
     ```

   - `firefly_golden_test.go`: the name of the flag in `TestGlobalFlags`, which makes sure that no operation has a flag
     of the same name.
   - The package of the component: what the value does. A setting that changes the connection also gets a test with a
     real one in `cmd/ff3/failures_integration_test.go`.
10. The documentation: the settings table in the [reference](reference.md#settings), and every page that describes the
    behaviour that the setting changes.

Text that has no valid form, such as a duration without a unit, is refused where it is parsed (`Parse` in
`config/internal/flags.go`, and `config/internal/duration.go`). A value that the component cannot use, such as a
negative timeout, is refused by the component: `Check` in `internal/adapter/firefly/api.go`. The error has a sentinel in
`internal/port/firefly_errors.go`, and `settingHint` in `internal/handler/firefly_errors.go` adds which variable and
flag to set, where that helps. Both give exit code 2.

To check, run `make lint unit-test`, and `make run-ff3 ARGS=help`, which must show the flag. These tests find a
missing step:

| Test | Checks |
| --- | --- |
| `TestEnvNamesAreUniqueAndFollowTheConvention` | The name of the environment variable |
| `TestYAMLKeysMatchFlags` | The line in `RegisterCLI` or the key in `file.go` |
| `TestEverySettingThroughEverySource` | The line in `effective.go` or the case in the test |
| Your case in `factories_test.go` | The value in `factories.go` |
| `TestGlobalFlags` | The list of names in that test |

A setting can be a `string`, a `bool` or a `time.Duration`. Another type needs a member of `SettingValue` and a case in
`Define` and in `Parse`, all in `flags.go`.

### Adding a constant

A fixed value that nobody can change, such as a size limit, is a constant in the package that uses it: `maxJSONInput` in
`internal/handler/firefly_single.go` is an example. `config/internal/const.go` holds only the defaults of settings.

### Adding a setting of one command

A command such as `version` can have settings of its own. The steps are those of a global setting, with these
differences. `--short` of `version` is the example in every file:

- The environment variable contains the command: `FIREFLY_VERSION_SHORT`.
- `flags.go`: the `Define` line goes into the function of the command, `RegisterVersion`.
- `file.go` and `model.go`: the field goes into the struct of the command, `FileVersion` and `Version`.
- `effective.go`: the `get` line goes into `loadVersion`.
- `factories.go`: `CLICommands` passes the value to the constructor of the command. The case for it goes into
  `TestCLICommands`.
- `effective_test.go`: the case goes into the table `command`. `TestGlobalFlags` stays as it is.

The first setting of a command also needs these parts:

1. `flags.go`: a `Register` function for the command.
2. `file.go`: a struct for its section, and a field of that type in `File` with the command as key.
3. `model.go`: a struct for its settings, and a field of that type in `CLIConfig`.
4. `effective.go`: a constant with the name of the command, a function like `versionSet`, a function like `loadVersion`,
   and a branch for it in `loadCommandSettings`.
5. `usage.go`: a case in `CLIUsage`, which prints its flags in the help, and `Args: "[flags]"` in the constructor of the
   command, which shows them in the usage line.
6. The tests: an entry in `commands()` of `config/internal/settings_test.go`, and in `effective_test.go` a table and a
   call of `check`.

To check, run `make lint unit-test` and `make run-ff3 ARGS="help <command>"`. The tests are those of a global setting;
the help is not covered, so look whether it shows the flags.

### Adding a command

An operation of the Firefly III API needs no Go code, see
[Keeping the CLI in sync with the API](firefly-iii-api.md#keeping-the-cli-in-sync-with-the-api). For any other command:

1. Write a constructor that returns a `cli.Command`: in `internal/handler` if the command calls a domain service,
   otherwise in `internal/cli`. It takes the streams (`cli.IO`), the services and an options struct as parameters.
   `NewVersionCommand` in `internal/cli/version.go` is the shortest example. If the command takes flags or arguments,
   set `Args`, such as `[flags]`: the help shows it behind the name.
2. Read inputs with `cli.ForEachInput`. It handles stdin, files and `-`, checks all files before it reads the first one,
   and refuses to wait for a terminal. A command that holds a whole input in memory passes a limit for its size. Only
   `init` asks questions, with `cli.Prompt`. It refuses to run without a terminal, so that no script waits for an
   answer.
3. Write results to `streams.Out` only. Everything else goes to the logger, which writes to stderr.
4. Add the command to `CLICommands` in `factories.go`. If it is the first one there that logs, give `CLICommands` a
   parameter for the logger; `RunCLI` has one. A command with a domain service gets a factory of its own, such as
   `InitCommand`, and `RunCLI` passes the result to `CLICommands`.
5. A flag that is no setting, such as `--dry-run` of `init`, is parsed as in `config/init.go`. It needs a branch in
   `loadCommandSettings` (`config/effective.go`) and a case in `CLIUsage` (`config/usage.go`).
6. Test it with fake streams, as in `internal/cli/io_test.go`, and add its name to `TestCLICommands` in
   `factories_test.go`, or to `TestRunCLI` in `run_test.go` if `RunCLI` passes it.

To check, run `make lint unit-test integration-test` and `make run-ff3 ARGS=help`, which must list the command.
The test of step 6 fails if step 4 is missing.

### Adding a command to the group tools

`tools` holds the commands that need several operations of the API. They are described with the same `cli.OperationSpec`
as the operations, so parsing and help are the same, but in a list of their own: the golden file covers only the API.
`link-transactions` is the example, and `edit-transactions` the one for several changes.

1. Add what the command reads and changes to the port, as methods with plain types: an interface such as `LinkAPI`,
   embedded in `FireflyAPI`, which is full at five entries: embed a further one in one of them. The words of the API,
   such as the names of its fields, stay in the adapter.
2. Write these methods in the adapter, such as `links.go`: the requests, the bodies and the reading of the answers.
   - Send every request with `Call`, and read lists with `CallAll`, which finds what is not on the first page.
   - Return `port.ErrAnswer` for an answer that lacks something, also if an ID in it is not valid. The next request
     would refuse such an ID, and that looks like a mistake in the command line.
   - A method that changes something needs a method of `guardedAPI` in the domain. Add every method to the lists in
     `firefly_guard_internal_test.go` and `requests_internal_test.go`.
3. Write a method of `domain.Firefly` with the rules of the command in a file of its own, such as `transaction_link.go`,
   and its errors in another one. It knows no JSON, and no names of arguments or flags: for a value that breaks a rule
   it returns an error such as `ErrSameTransaction`, and the handler names the argument.
   - Do all reads and checks before the first change. A dry run is a field of the request and leaves out only the
     changes.
   - If the answer to a change is lost, say in the error that the change may have been made. That is so after
     `ErrTransport`, `ErrServer`, `ErrUnexpected` and `ErrAnswer`.
4. Write the handler in `internal/handler`, such as `tools_link.go`: a function that returns the `cli.OperationSpec`,
   and a method of `fireflyRun` that calls the domain and prints the result with `writeLine`.
   - `OperationID` is the operation that changes something: the read-only mode refuses the command because of it. Set
     `Changes`, which gives it `--dry-run`.
   - Check the input as such before the call: IDs with `Validate`, which has the rule for them, and texts for UTF-8.
     Return a wrong value as a `port.InvalidRequestError`.
   - Everything in an error that names a command or a flag, or says what to do, is added here.
   - If the command makes several changes, the domain hands over the result of each one before it sends the next, as
     `EditTransactions` does with its function `report`, and the handler prints it at once. Otherwise an interruption
     hides what was already done.
5. Add both to `tools()` in `tools.go`. This sets `Group` and `Tool`; `Tool` means no `--batch`, and a dry run that
   needs address and token.
6. Test the requests and the unusable answers in the adapter, the rules in the domain, the output and the error texts in
   the handler, and all of it together in `tools_integration_test.go` of `cmd/internal/compose`: a dry run sends only
   GET requests, `--read-only` and a usage error send none.
7. Add a row to the table in the [reference](reference.md#tools).

To check, run `make lint unit-test integration-test` and `make run-ff3 ARGS="help tools"`. `TestTools` in
`firefly_golden_test.go` checks the flags of every command of the group, and that no group of the API has its name.

### Adding a command with a new external system

A command that needs another external system gets a port, an adapter, a domain service and one factory for each of them.
The `firefly` files of every layer are the example. A smaller one is `init`, see
[Setting up a connection](#setting-up-a-connection).

### Adding a mock

The tests use small fakes written by hand. For generated mocks, set up mockery v3:

1. Add the tool: `cd tools && go get -tool github.com/vektra/mockery/v3`.
2. Create `internal/mock/.mockery.yaml` with at least one interface, because mockery fails on an empty list:

   ```yaml
   ---
   template: testify
   filename: "{{.InterfaceName}}_mock.gen.go"
   template-data:
     unroll-variadic: true
   packages:
     github.com/mspoeri/fireflyiii-cli/internal/port:
       interfaces:
         FireflyAPI:
       config:
         dir: portmocks
         pkgname: portmocks
   ```

3. Create `internal/mock/generate_test.go`:

   ```go
   //go:build generate

   //go:generate go tool -modfile=../../tools/go.mod github.com/vektra/mockery/v3
   package mock_test
   ```

4. Run `make generate` and `go mod tidy`, and commit the generated files. `internal/mock/portmocks` must now contain
   `FireflyAPI_mock.gen.go`, and a second `make generate` must change nothing.
