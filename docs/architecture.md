# Architecture

How the code of `ff3` is structured, why it is built this way, and how to extend it. [Development](development.md)
covers building and testing.

## Layers

`ff3` uses a hexagonal architecture: the business rules are at the center and depend on neither the command line nor
HTTP.

- The **domain** contains the business rules.
- A **port** is a Go interface that declares what the domain needs from outside, for example from Firefly III or the
  keychain.
- An **adapter** implements a port for one external system.
- A **handler** turns a command line into calls to the domain, and the result into output.
- **Compose** creates all of these and connects them.

So a rule such as read-only mode is in one place and applies to every command. The rules can be tested without a server,
because a fake replaces the adapter.

One question per package decides whether code belongs there:

| Package | Code belongs here if the answer is yes | Imports from this module |
| --- | --- | --- |
| `cmd/ff3` | Does it need the process: environment, signals, standard streams, exit code? | `compose`, `exitcode`, `cli` |
| `cmd/internal/compose` | Does it create a component or connect two of them? | All layers |
| `cmd/internal/compose/config` | Does it resolve a setting, or parse the command line? | `port`, `cli`, `apperror` |
| `internal/cli` | Would a command-line program that has nothing to do with Firefly III need it? It selects the command, prints the help, opens inputs, asks questions in the terminal, and holds `version` and `licenses` | `apperror`, `version` |
| `internal/handler` | Is it about what the user types or reads: command names, input text, output, error messages? | `domain`, `port`, `cli`, `apperror` |
| `internal/domain` | Does it decide whether a request or a change is allowed or needed, or in what order they are made? | `port` |
| `internal/port` | Does it only describe what the domain needs from outside? | None |
| `internal/adapter/firefly` | Would it change if Firefly III changed: accepted values, requests, pagination, responses? | `port`, its own `client` |
| `internal/adapter/keychain` | Would it change with the keychain of the operating system? | `port` |
| `internal/adapter/configwriter` | Is it about changing the config file safely? | `port` |
| `internal/adapter/firefly/client` | Never by hand: it is [generated](#generated-code) | None |

The other packages are helpers. `internal/apperror` defines the error classes, `cmd/internal/exitcode` maps them to exit
codes, `internal/logging` creates the logger, `internal/version` holds the build version, and `internal/licenses` the
license texts.

### Code placement

| Code | Location | Example |
| --- | --- | --- |
| A rule about when something may be done | `internal/domain` | Read-only mode, `firefly_guard.go` |
| The decision whether a request or a change is needed | `internal/domain` | No new link if there is one already, `transaction_link.go` |
| Advice to the user, or the name of a flag or variable in an error | `internal/handler`, or `compose/config` for the settings | "set FIREFLY_TOKEN or --token", `firefly_errors.go` of the handler |
| Input validation that does not depend on the API | `internal/handler` | Duplicate fields in JSON, `firefly_duplicates.go` |
| Input validation that depends on the API | The adapter | Unknown body fields, `body.go` |
| An HTTP status, a header, the JSON of an API request | The adapter | `statusKind` in `outcome.go` |
| A file format or data format | The adapter for data of an external system, the handler for input and output of commands, `compose/config` for the config file | Lines of a batch, `firefly_envelope.go` of the handler |
| An interface to another system, including a local one | `internal/port/<subject>.go`, and an adapter in `internal/adapter/<system>` | `keychain.go` |
| The errors of that interface | `internal/port/<subject>_errors.go` | `keychain_errors.go` |
| The error for a violated rule | `internal/domain/<subject>_errors.go` | `ErrSeveralSplits` in `transaction_link_errors.go` |
| A setting | `compose/config`, see [Adding a global setting](#adding-a-global-setting) | `--timeout` |
| A secret that requests need | It is a setting: resolved in `compose/config`, and fetched by compose if it is stored elsewhere | The token in the keychain, `token.go` |
| A fixed value that is not configurable | A constant in the package that uses it. `const.go` in `config/internal` holds only the defaults of settings | `maxJSONInput` in `firefly_single.go` |

### Business logic

Business logic is the decision whether a request or a change is allowed or needed, or in what order they are made. The
accounting rules are in Firefly III. The domain contains only what `ff3` adds: [read-only
mode](reference.md#read-only-mode), the refusal of an update that leaves out something that Firefly III can then delete,
and the rules of the commands that combine several requests.

How an external system behaves is not business logic. It is a fact, known to the adapter. Three examples, where an
operation is one kind of API request, such as `storeCategory`:

| Fact, in the adapter | Decision, in the domain |
| --- | --- |
| An update of some transactions would give all splits the same account (`NotUpdatable`) | `tools edit-transactions` skips such a transaction and continues with the next one |
| An operation changes something (`Changes`): all except GET requests, plus two GET requests that trigger an action, `getCron` and `testNotification` | Read-only mode refuses it, and every operation that the domain does not know |
| An update leaves out a split, a recurring transaction, the role of a user or the location of a tag, which the server can then delete (`Loss`) | `Call` refuses it with a `LossError`. It allows one case: the body has nothing but the IDs of recurring transactions, because the API has no other way to delete one |

If a new GET operation triggers an action, add it to `changes` in `meta.go` of the adapter and to `TestSafetyFlags`.

An adapter may reject a value that the server would misinterpret, because that is a fact too. But an `if` in compose, a
handler or an adapter that decides whether a change is allowed or needed is probably misplaced. The handler asks the
user; the domain says when the question is allowed. For example, `CanSaveInFile` in `setup.go` decides whether `init`
may offer to save the token in the config file. `--yes` is neither a question nor business logic: it only confirms the
command line, and `config` checks it.

### Ports

A port contains only definitions:

- Allowed are interfaces, types, constants, errors made with `errors.New`, and the methods `Error` and
  `Unwrap` of types named `...Error`. The methods may combine facts in one `return`, but never choose between texts or
  give advice.
- Not allowed are all other functions, methods and variables, such as a compiled regular expression.

The domain, handlers and adapters all use the port. Logic there would belong to none of them, and tests could not
replace it with a fake.

- A port follows what the domain needs, not how the external system is built. One exception: the description of the
  operations, such as `Usage` and `BodyFields`, is there for the handler, which builds the commands from it.
- A port and its errors have files with matching names: `keychain.go` and `keychain_errors.go`.
- The port uses the terms of the domain. It returns a kind of result or a kind of error, never a status code. It does
  not expose generated types, because they would couple the domain to the API. It uses plain types such as `Link`.
- The port carries facts. The advice is worded where the command line is known: in the handler, and in `config` for the
  settings. The same goes for errors of the domain and of adapters.
- A handler may use the types and errors of the port, but calls only the domain. Otherwise it could bypass a rule.

### Compose

`cmd/internal/compose` is the only package that creates components. A factory in `factories.go` copies the settings into
the `Options` of a component and calls its constructor.

Compose resolves the settings, creates the components and connects them. It decides nothing about a command.

- Compose calls an adapter only to list the operations, to get the value of a setting through the port, or to close it
  in `RunCLI`.
- A client gets everything that is the same for every request when it is built. It fetches none of it during a request.
- If the token is the word `keychain`, compose fetches the real one once, through `port.Keychain`, before it creates the
  Firefly client. The client sets it as a constant in its transport.
- `RunCLI` takes the list of operations from the adapter, because the flags of the commands depend on it. The list needs
  no settings, so the command line is parsed before the token is fetched.

All adapters are created for every command, even for `ff3 version`, which needs none. So their constructors open nothing
and cannot fail, and `Check` reports a missing address or token when a command needs them.

### Layer rules

The `depguard` rules in `.golangci.yaml` list what each layer must not import, with the reason. `make lint` checks them.
Misplaced code without a forbidden import is only found in review.

| Rule | Checked by |
| --- | --- |
| The domain imports only the standard library, without `net/http` and `database/sql`, and `internal/port`. A library that it needs is added to the list after asking | `depguard`: `domain-allow`, and `domain`, which also covers its tests |
| The port imports no other layer | `depguard`: `port` |
| The port holds definitions only | `TestNoLogic` in `internal/port` checks the declarations and the method bodies; a reviewer checks the texts for advice |
| Handlers and adapters do not import each other, and an adapter does not import the domain | `depguard`: `handler`, `adapter` |
| `internal/cli` does not import handlers; they plug into it | `depguard`: `infrastructure` |
| No layer below the top-level `internal` imports `flag` or reads the config file as settings. Only adapters may parse YAML there, because an external system may use it. `configwriter` gets the function that knows the keys, `config.EditConnection`, from compose | `depguard`: `central-config`, `central-config-yaml`; a reviewer checks what an adapter reads |
| Only `cmd/ff3/main.go` reads the environment | `forbidigo` |
| The domain accesses `FireflyAPI` only through `guardedAPI`, which refuses changes in read-only mode | `TestNoBypass` and `TestEveryMethod` in `internal/domain` |
| An adapter does not import `cli`, `apperror` or `logging`. It gets the logger as a parameter | A reviewer |
| The other rules under [Ports](#ports) and [Compose](#compose), and the locations under [Code placement](#code-placement) | A reviewer |

## Command execution

`echo '{"name": "Food"}' | ff3 categories store` starts in `cmd/ff3/main.go`, which passes the arguments, streams and
other process inputs to `RunCLI` in `run.go` of compose. So tests can run the whole program without starting a process.
`RunCLI` is the best place to start reading:

1. `config.LoadCLI` resolves the settings and extracts the command name. A flag takes precedence over the environment
   variable, then the config file, then the default. The logger is created next.
2. `config.LoadOperation` parses the verb, the flags and the arguments of the command, with the list of operations.
3. `config.LoadToken` fetches a token that is in the keychain, for every command of Firefly III, even for a dry run.
   `init` asks the keychain itself, through the domain.
4. The factories create the other adapters, with the token in the client, and the domain services.
5. `InitCommand` and `FireflyCommands` create the commands with a domain service, and `CLICommands` adds `version` and
   `licenses`. The dispatcher of `internal/cli` runs the selected one.

The handler then runs the command:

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

- `Allow` and `Check` run before any input is read. `Call` checks read-only mode again, so no command can bypass it.
- `Call` can send [lookups](#lookups) before the request.
- `Validate` runs the checks of `Call` that need no request. The handler calls it for all inputs before it sends the
  first one, so an error in the third file does not leave two objects behind. Only a [batch](#batch-processing) is
  processed line by line.
- `--dry-run` skips `Allow` and `Check`, and prints the request after `Validate`.
- `--all` uses `CallAll` instead of `Call`, see [Pagination](#pagination).
- A command of the group [`tools`](reference.md#tools) calls one method of the domain instead of `Call`, which sends
  several requests. Its dry run reads from the server, so it needs the address and the token.

Errors are returned to `cmd/ff3`. The adapter or the domain reports what happened, and the handler completes the
message, see [Ports](#ports). It also adds `apperror.ErrUsage` to usage errors. `cmd/ff3` prints the error and sets the
exit code: 2 for all errors that match `ErrUsage`, otherwise 1.

## Settings

Every setting is declared once, in `config/internal`, and resolved once, at startup. So a component cannot depend on a
flag or a variable that its constructor does not show. The paths are relative to `cmd/internal/compose`:

| File | Content |
| --- | --- |
| `config/internal/` | The declaration of every setting: `const.go` the default, `env.go` the environment variable, `flags.go` the flag and its help text, `file.go` the key in the config file |
| `config/model.go` | `CLIConfig`, the configuration that the factories receive |
| `config/effective.go`, `config/path.go` | `LoadCLI`: finds the config file and resolves the settings |
| `config/token.go` | `LoadToken`: fetches the token from the keychain |
| `config/operation.go`, `config/parse.go` | `LoadOperation`, and the flag parser that both use |
| `config/usage.go` | The flags and verbs in the help |
| `config/init.go`, `config/edit.go` | For `init`: its flag and the path of the file to write; `EditConnection`, which changes the text of the file |

The flags of an operation are not settings. They have no environment variable and no key in the config file, because a
forgotten `FIREFLY_LIMIT` would silently change every request.

## Connection setup

`ff3 init` asks for the address and the token, tests them and saves them, see the [reference](reference.md#set-up). The
handler (`init*.go`) contains the questions and texts, `Setup` in the domain the rules:

- `Connect` first sends a request without a token (`Probe`). It sends the token only if the server refuses that request
  with the message of Firefly III. So a login page does not get the token. A server that imitates the message does.
- `ConfigWriter.Find` tries the change in memory before the first question, so a file that cannot be changed is reported
  at once.
- `SaveInKeychain` first writes the checked new config file to a temporary file, then stores the token, then replaces
  the old file. In the other order, a failure of the keychain would leave a file that refers to a missing token.
- A stored token is not removed if the last step fails, because the old file may use it.
- `go-keyring` has no time limit, so the adapter waits for at most a minute. After that, the token may still be stored
  (`ErrMaybeStored`).

### Terminal input

`Prompt` in `internal/cli` reads the answers. No part of a pasted token may reach the next question, which would show it
or take it as an answer.

- It reads one byte at a time, because a buffer would swallow input for the next question.
- Hidden input uses raw mode, because `term.ReadPassword` is limited to 1024 bytes on macOS, and a token is longer.
- Most terminals mark pasted text, so a line break in it does not end the input. Without marks, the user types a random
  code that is shown after the first line.
- An empty line is not an answer, because more text can follow. So the current token needs the word `keep`.

## Extending ff3

### Adding a global setting

A setting has a flag, an environment variable, a key in the config file and a default. The example is a made-up
`--user-agent`:

1. `config/internal/const.go`, the default: `DefaultUserAgent = "ff3"`.
2. `config/internal/env.go`, the environment variable: `EnvUserAgent = "FIREFLY_USER_AGENT"`. The name is `FIREFLY_` and
   the flag in capitals, written out so that it can be searched for.
3. `config/internal/flags.go`, the flag, and the line `Define(s, UserAgent())` in `RegisterCLI`:

   ```go
   func UserAgent() Setting[string] {
       return Setting[string]{"user-agent", EnvUserAgent, "User-Agent header of the requests", DefaultUserAgent}
   }
   ```

4. `config/internal/file.go`, a pointer field in `File`, with the name of the flag as key:

   ```go
   UserAgent *string `yaml:"user-agent"`
   ```

5. `config/model.go`, a field in the struct of the component, here `UserAgent string` in `Firefly`.
6. `config/effective.go`, a line in `LoadCLI`: `get(l, &cfg.Firefly.UserAgent, file.UserAgent, internal.UserAgent())`.
7. `factories.go`: pass the value on, here as `UserAgent: cfg.UserAgent` in `firefly.Options`, which gets the field too.
8. `factories_test.go`: a test that the value reaches the component. Only this test fails if step 7 is missing.
9. The other tests:
   - `config/effective_test.go`: a case in the table `global` of `TestEverySettingThroughEverySource`, with a value that
     is not the default. A default other than the zero value also goes into `TestDefaults`.
   - `firefly_golden_test.go`: the name of the flag in `TestGlobalFlags`, which makes sure that no operation has a flag
     of the same name.
   - The package of the component: what the value does. A setting that affects the connection also gets a test with a
     real connection in `cmd/ff3/failures_integration_test.go`.
10. The settings table in the [reference](reference.md#settings), and every page that describes the behaviour that the
    setting changes.

Malformed text, such as a duration without a unit, is rejected where it is parsed (`Parse` in `flags.go`). A value that
the component cannot use, such as a negative timeout, is rejected by the component (`Check` in `api.go` of the adapter),
with a sentinel in the port. `settingHint` in the handler adds which variable and flag to set.

To check, run `make lint unit-test`, and `make run-ff3 ARGS=help`, which must show the flag. These tests find a missing
step:

| Test | Checks |
| --- | --- |
| `TestEnvNamesAreUniqueAndFollowTheConvention` | The name of the environment variable |
| `TestYAMLKeysMatchFlags` | The line in `RegisterCLI` or the key in `file.go` |
| `TestEverySettingThroughEverySource` | The line in `effective.go` or the case in the test |
| Your case in `factories_test.go` | The value in `factories.go` |
| `TestGlobalFlags` | The list of names in that test |

### Adding a setting of one command

The steps are the same as for a global setting, with these differences. `--short` of `version` is the example in every
file:

- The environment variable contains the command: `FIREFLY_VERSION_SHORT`.
- `flags.go`: the `Define` line goes into the function of the command, `RegisterVersion`.
- `file.go` and `model.go`: the field goes into the struct of the command, `FileVersion` and `Version`.
- `effective.go`: the `get` line goes into `loadVersion`.
- `factories.go`: `CLICommands` passes the value to the constructor of the command, tested in `TestCLICommands`.
- `effective_test.go`: the case goes into the table `command`.

The first setting of a command also needs, as for `version`: a `Register` function in `flags.go`, a struct in `file.go`
and in `model.go`, a constant, a load function and a branch in `loadCommandSettings` in `effective.go`, an entry in
`commands()` of `settings_test.go`, and a table in `effective_test.go`. The help needs a case in `CLIUsage` (`usage.go`)
and `Args` in the constructor of the command. No test covers the help.

### Adding a command

An operation of the Firefly III API needs no Go code, see [Keeping the CLI in sync with the
API](firefly-iii-api.md#keeping-the-cli-in-sync-with-the-api). For any other command:

1. Write a constructor that returns a `cli.Command`: in `internal/handler` if the command calls a domain service,
   otherwise in `internal/cli`. It takes the streams (`cli.IO`), the services and an options struct as parameters.
   `NewVersionCommand` in `internal/cli/version.go` is a short example. `Args`, such as `[flags]`, shows in the help
   what the command accepts.
2. Read inputs with `cli.ForEachInput`. It checks all files before it reads the first one, and does not wait for a
   terminal. A command that keeps a whole input in memory passes a size limit. Questions use `cli.Prompt`, and the
   command refuses to run without a terminal, so that no script waits for an answer.
3. Write results to `streams.Out` only. Everything else goes to the logger, which writes to stderr.
4. Add a command without a domain service to `CLICommands` in `factories.go`. A command with a service gets its own
   factory, like `InitCommand`, and `RunCLI` passes the result to `CLICommands` in the parameter `others`.
5. Parse a flag that is not a setting, such as `--dry-run` of `init`, as in `config/init.go`. It needs a branch in
   `loadCommandSettings` and a case in `CLIUsage`.
6. Test it with fake streams, as in `internal/cli/io_test.go`. Its name also goes into `TestCLICommands` in
   `factories_test.go`, or into `TestRunCLI` in `run_test.go` if it has a service.

To check, run `make lint unit-test integration-test` and `make run-ff3 ARGS=help`, which must list the command.

### Adding a tools command

The `tools` group contains commands that need several API operations. See `link-transactions` for an example, and
`edit-transactions` for one with several changes.

1. Port: add what the command reads and changes as methods with plain types, in an interface such as `LinkAPI`.
   `FireflyAPI` embeds these interfaces. It already has five, the limit of the linter, so embed a new interface in one
   of them. A method that changes something also needs a constant with the ID of its operation, such as
   `OperationStoreTransactionLink`.
2. Adapter: write these methods, as in `links.go`.
   - Send every request with `Call`, and read lists with `CallAll`.
   - Return `port.ErrAnswer` for an incomplete response, and for one with an invalid ID. Otherwise the next request
     would report a usage error.
   - Add every method to the list in `requests_internal_test.go`.
3. Domain: write a method of `domain.Firefly` in its own file, such as `transaction_link.go`, and its errors in another
   one. It does not know JSON or flags: it returns `ErrSameTransaction`, and the handler names the argument.
   - Do all reads and checks before the first change. A dry run leaves out only the changes.
   - If the response to a change is lost, the error must say that the change may have been made. This applies to
     `ErrTransport`, `ErrServer`, `ErrUnexpected` and `ErrAnswer`.
   - A method of the port that changes something needs a method of `guardedAPI`, which checks read-only mode with that
     constant. Add every method to the lists in `firefly_guard_internal_test.go`.
4. Handler: write a function that returns the `cli.OperationSpec`, and a method of `fireflyRun` that calls the domain
   and prints the result with `writeLine`, as in `tools_link.go`.
   - `OperationID` is the operation that changes something: read-only mode uses it to refuse the command. Set `Changes`,
     which gives it `--dry-run`.
   - Check IDs with `Validate`, and text for valid UTF-8. An invalid value is a `port.InvalidRequestError`.
   - If the command makes several changes, print the result of each one before the next is sent, as `edit-transactions`
     does. Otherwise an interruption hides the changes already made.
5. Add both to `tools()` in `tools.go`, and a row to the table in the [reference](reference.md#tools).
6. Test each layer, and all of it together in `tools_integration_test.go` of compose: a dry run sends only GET requests,
   and `--read-only` and usage errors send none.

To check, run `make lint unit-test integration-test`.

### Adding an external system

The system can be a server or local. Example: the keychain.

1. `internal/port/keychain.go`: the interface that the domain needs, and its types. The errors go into
   `keychain_errors.go`.
2. `internal/adapter/keychain/`: a type that implements the interface, and `New` with an `Options` struct. It maps the
   errors of the system to those of the port. Ask before you add a module, and add its [license
   texts](development.md#license-texts).
3. `internal/domain/setup.go`: the service, which gets the port as a parameter of its constructor, with the rules. Their
   errors are in `setup_errors.go`. `guardedAPI` covers only Firefly III: if read-only mode should cover the new system
   too, this service refuses the change, and its factory passes `ReadOnly` to it.
4. `internal/handler/init*.go`: a constructor that takes the streams and the service and returns the command, and the
   texts of its errors.
5. `factories.go` of compose: `KeychainAdapter`, `SetupDomain` and `InitCommand`. The port has no factory, because an
   interface is not instantiated: `SetupDomain` takes it as a parameter. `RunCLI` calls all three.
6. `CLIProcess` in `run.go`: a field for everything that tests must not use for real. Only `main.go` fills `GetSecret`
   and `SetSecret` with the functions of the real keychain.
7. Tests: the adapter with a fake system, the domain with a fake of the port, the handler with fake streams, the
   factories in `factories_test.go`.
8. The [reference](reference.md), and the settings, if any.

To check, run the same commands as for [a command](#adding-a-command).

### Adding a mock

The tests use hand-written fakes. For generated mocks, set up mockery v3:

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

4. Run `make generate` and `go mod tidy`, and commit the generated files.

## Generated code

`make generate` runs oapi-codegen twice on `api/firefly-iii/v1.yaml`, the API description of Firefly III. The file
`overlay.yaml` next to it holds [our corrections](firefly-iii-api.md#keeping-the-cli-in-sync-with-the-api). The second
run replaces the client template:

| Output in `internal/adapter/firefly/client` | Configuration in `api/firefly-iii` | Content |
| --- | --- | --- |
| `api.gen.go` | `client.yaml`, `constants.tmpl` | Models, parameters, a client with one method per operation |
| `operations.gen.go` | `operations.yaml`, `operations.tmpl` | The table of operations: `Bindings()` |

For each operation, `Bindings()` has typed variables for path, query and body, and a function that passes them to the
client. `binding.go` in the adapter fills the variables by reflection, so one implementation handles all operations. The
table contains no logic: `TestNoLogic` of that package fails if the template adds some.

- UUIDs, e-mail addresses and embedded JSON are plain strings, because `ff3` does [not check
  formats](#request-validation). Dates are strings of the type `Date`, which the date check looks for.
- The client that parses responses is not generated, because responses are passed on unparsed. Its template,
  `no-client-with-responses.tmpl`, must not be empty, or oapi-codegen uses the built-in one.
- `constants.tmpl` is the oapi-codegen template for enums plus a `Values` method, because the generated `Valid` cannot
  list the allowed values. Compare it with upstream when you upgrade oapi-codegen, see `client.yaml`.

## Naming

`FireflySpecs` in `internal/handler/firefly_names.go` derives the names of all commands from the API description:

- The group is the first part of the path after `/v1`: `/v1/accounts/{id}` belongs to `accounts`.
- The verb is the operation ID without the noun of the group, and without a `by` in front of it. A noun after `without`
  stays.
- A flag is the name of the query parameter without `[]`, and with `-` for `_`.
- Path parameters become arguments, in the order of the path.

| Operation ID | Group | Verb |
| --- | --- | --- |
| `listTransactionByAccount` | `accounts` | `list-transaction` |
| `listTransactionWithoutBudget` | `budgets` | `list-transaction-without-budget` |
| `getAccountsAC` | `autocomplete` | `get-accounts` |

Three lists in this file are maintained by hand:

- `groupAliases`: other words that operation IDs use for a group, such as `ac` in the last row.
- `FireflyVerbOverrides`: verbs for names that would collide or be misleading. `primaryCurrency` sets the primary
  currency, so it is `set-primary`. An override also keeps a name when upstream renames the operation.
- `confirmedOperations`: the operations that need `--yes`, because one call can delete all objects of a type or all data
  of a user. Adding one breaks scripts that use it.

`cmd/internal/compose/testdata/commands.golden` lists every command of the API with its flags and route. `TestGolden`
compares it, so a new API description cannot silently rename a command.

## Request validation

`ff3` rejects input that Firefly III would misinterpret or silently ignore, with exit code 2, and also some input on
which Firefly III ends with a server error. Mistakes that Firefly III reports with a message are left to the server.

**The command line** is checked first, by `LoadOperation`. It rejects misplaced flags, because they would have no
effect:

- A flag does not take the name of a switch or of a global flag as its value. In
  `recurrences trigger 1 --date --dry-run`, the date is missing. Without this check, the request would be sent.
- For the same reason, such a name is rejected inside an argument, as in `"1 --dry-run"`, and inside a value if the
  operation changes something. A search may contain any text, but a value that is such a name, alone or followed by `=`,
  needs the form `--query=...`.
- A global flag after the command is rejected before it is treated as an argument. Otherwise the error for
  `accounts get 1 --token ...` would show the token.

**The JSON text** is checked next, by the handler (`firefly_json.go`, `firefly_duplicates.go`):

| Refused | Reason |
| --- | --- |
| Bytes that are not UTF-8, a byte order mark at the start, an unpaired surrogate such as `\ud800` | PHP cannot parse such a body: the server treats it as empty and may report success |
| No value, a syntax error, more than one value | The same: the server treats such a body as empty |
| Duplicate fields, at every level | The server applies only the last one |

**Everything that depends on the API** is checked last, by the adapter (`binding.go`, `body.go`, `content.go`,
`search.go`):

| Part | Refused | Reason |
| --- | --- | --- |
| Path, an ID | Anything but a number from 1 to 2147483646 in digits | The server reads only the leading number, so `accounts delete "1 x"` would delete the account 1. It reads a larger number as 2147483646, except for users |
| Path, anything else | Empty, `.` and `..` | The request would have another path: with an empty tag or `.`, it is `tags/`, the list of tags |
| Query names | Unknown; required and missing | In a batch the names come from the user, and the server ignores a name that it does not know |
| Query values | Empty or only spaces; the wrong type; not in the enum | The server drops many empty filters and returns everything |
| Query values and body fields with [the name of an ID](firefly-iii-api.md#ids) | Anything but digits, and more than 64 bits; in the query also 0 | The server reads `1e1` as 10 and `abc` as no ID: a transaction gets another account, and a filter is dropped |
| Path and query values with the format `date` | Anything but an existing day `YYYY-MM-DD` | The server reads some values as another day: `exchange-rates delete-on-date` with `2026-01-0x` would delete the rate of 2025-12-31 |
| Query values `start` and `end` | A start later than the end | Some lists swap the two dates, others return nothing |
| The query of `search transactions` | An operator that the server knows but has no code for, such as `created_on` | The search ends with a server error |
| The query of `search transactions` | An amount that is not a number; anything but `true` and `false` for a yes-or-no operator; the search for a missing external ID or URL | The server finds something else: `amount_more:abc` matches everything, and `has_any_tag:no` what has a tag |
| Body fields | Unknown; values of a wrong type or not in the enum | The server ignores unknown fields: with `nmae` for `name`, an update would report success and change nothing |
| Body fields and keys of a map with the format `date` or `date-time` | A day that does not exist, with or without a time | The server would book a transaction of 2026-13-01 on today |
| Body fields | Missing, if the overlay lists them under [`x-ff3-required`](firefly-iii-api.md#required-body-fields) | Their values are lost without an error: an update of a user without `role` removes the role |
| Splits in `transactions store` and `transactions update` | A part of `latitude`, `longitude` and `zoom_level` | A new split gets no location, without an error. For an existing one, the answer is a server error |
| Actions in `rules store` and `rules update`, triggers in `rules update` | No `value`, unless the server reports that itself | The answer is a server error that does not name the item |
| `attachable_type` in `attachments update` | Without `attachable_id` | The server ignores it and reports success |
| `object_group_id` with the value 0 | In `piggy-banks update` without `object_group_title`, in `accounts update` next to a title | The server ignores the ID of the one and the title of the other, and reports success |
| `data` in `preferences store` | `null` and a text without visible characters | The server deletes the preference of that name and reports success |
| `rules validate-action-expression`, `currencies list-exchange-rates` | Every request (`uselessOperation`) | The server calls every expression valid, and has no code for the other. The commands exist because every operation of the API description has one |

- Except for the cases in the table, `null` is accepted in every field, but not as the whole body, and an ID in a body
  can be `""` or 0: these remove a link. Another exception is a field called `id`, the ID of the object itself: with
  `""` or `null`, the server can delete the transaction of a recurrence.
- The bytes of the input are sent unchanged. Re-encoding the parsed value would lose an explicit `null`.
- `--print-fields` uses the same Go types as the check, so every printed field is accepted.

Not checked:

- The `required` lists of the API description, because [several are wrong](firefly-iii-api.md#required-fields).
- Formats, because Firefly III accepts more than its description says. Dates in the path and in queries are checked. A
  date in a body can contain a time or, in some fields, `tomorrow`.
- Dates in the text of a search or of a rule trigger. Only the server knows which part of the text is a date.
- Unknown operators in the query of `search transactions`. They only cause a warning, because a newer server may support
  them. An empty value only causes a warning too, because a search changes nothing. `tools edit-transactions` refuses
  both, because it changes everything that the search finds.
- The amounts of the search operators with `_balance_` in their name.
- Whether an ID exists, except in a [lookup](#lookups). The server reports most unknown ones.
- Path values against their enum. The server accepts names that the description lacks, for example
  `configuration.enable_exchange_rates` for `configuration get-single`.
- The text of an upload.

### Lookups

Some requests are only wrong because of what the server has stored. `Call` reads that first. The domain asks the adapter
for the `Loss` of an update (`loss.go`), and the adapter checks the rest in `checkStored` (`lookup.go`, `report.go`):

| Request | Refused | Reason |
| --- | --- | --- |
| [Reports](reference.md#ids-in-reports) | An ID that does not exist, an account of another type | The server ignores it, and without another ID the report has the data of everything |
| `tags` and `preferences` with a name that starts with a number | The server finds another entry, or the number is the name of one entry and the ID of another | If there is no such name, the server takes the number for an ID |
| Bodies with `object_group_id` and `object_group_title` | The two are different groups | The server uses the ID for an account and the title for the others |
| `accounts update` with `null` in a field of the location | The account has a location | The server keeps it and reports success |

For a recurrence or a link type without transactions, `list-transaction` returns an empty list without sending the
request, because the server would return all transactions.

- A refusal has the exit code 1 and not 2, because requests were sent. If the entry does not exist, the
  `InvalidRequestError` also matches `ErrNotFound`.
- A failed lookup matches `ErrNotSent`. Without it, a batch would report the result `unknown` after a timeout.
- Lookups are not cached between the lines of a batch, because an entry can be deleted while the batch runs.
- A new kind of `Loss` needs a case in `lossCheckOf` (`loss.go`), a `LossKind` in the port and a hint in `lossDetail`
  (`firefly_errors.go` of the handler).

## HTTP client

`api.go` of the adapter sends the requests, and `outcome.go` maps the responses to results or errors of the port.

- Redirects are not followed, because the transport would send the token to another host too.
- The [timeout](reference.md#timeout) limits each pause, not the whole request, so that long downloads work.
- Failed requests are not retried. After a broken connection, it is unknown whether a transaction was created.
- The handler buffers a JSON response, up to 64 MiB, before it prints it. So a truncated response causes no broken
  output. Binary responses are streamed.
- "check the access token" appears only if the message of a 401 is exactly `Unauthenticated.`; others are about
  permissions.
- A new kind of error needs a sentinel in the port, a case in `statusKind` (`outcome.go`) and a name in `answerKind`
  (`firefly_errors.go` of the handler).

The first signal cancels the context of the request, which stays active until the output is written. A second signal
terminates the process immediately.

## Pagination

`CallAll` in `pages.go` of the adapter requests the pages one by one and merges them. An operation has `--all` if it has
a `page` parameter and `data` in its response is an array.

- The entries are copied unchanged. Only a transaction whose splits are on several pages is merged.
- Firefly III counts some searches by database row, so a split with three tags can be on several pages. `confirm`
  distinguishes this from a list that has changed.
- If the pages are inconsistent, `CallAll` returns an error, because a list with missing entries would look complete.
  Its comment lists the changes that it cannot detect.
- The size limit of a single response applies to all pages together. Memory use can reach ten times the size of the
  list.

## Batch processing

The [reference](reference.md#batch-input) describes the format. `firefly_batch.go` of the handler checks a line, sends
it and writes the result before it reads the next one. So the input size is unlimited, and a program can read a result
before it writes the next line.

- A failed line does not stop the batch, because the lines are independent.
- `unknown` is used for every transport error except in a [lookup](#lookups), even for a refused connection. The adapter
  does not distinguish them, so the change may have been made.

The help shows an example line for every command with `--batch` (`example.go` of the adapter, `firefly_example.go` of
the handler). `TestBatchExamples` runs it. Running a copied line must be safe:

- If the command changes something, arguments and IDs are placeholders that match no object, such as `<tag>`.
- If a user replaces only the ID, an update may overwrite at most a name or a preference. So other values, such as
  dates, are placeholders that `ff3` rejects. `refusedExamples` in the test lists these lines.

## Secrets

There are two secrets: the access token, and the cron token, which is an argument of `cron get`. Neither may appear on
stderr or in the output of a dry run.

- Log lines and transport errors contain the route from the API description, such as `/v1/cron/{cliToken}`, and not the
  real URL. They also leave out content types, which can contain anything.
- `redact.go` masks a secret argument in a dry run, and replaces both tokens in error responses and transport errors, in
  case a server echoes the request.
- `init` does not repeat an argument or a rejected address in its errors, because either can be a misplaced token.
- `net/http` logs some messages that quote the server to the standard logger. So `cmd/ff3/main.go` silences that logger
  first.
- Usage errors truncate an argument that starts with a dash at the first `=` or whitespace (`cli.ShownArg`), so a
  misplaced `--token=...` does not reveal the token.

Not covered:

- A token inside an argument or value that does not start with a dash, as in `accounts "get --token ..."`, is printed as
  typed. So are the name of an unreadable config file and an invalid date after `--`.
- A successful response is printed as received, even if it contains the token.
- If the connection breaks within an echoed token, its first part can appear.
- Text that is typed before `init` asks for the token is visible.
- If `init` is killed while it saves the token in the config file, a temporary file with it can remain.
- On Linux, `go-keyring` sends the token unencrypted over the session bus.
