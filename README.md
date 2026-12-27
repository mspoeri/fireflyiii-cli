<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img src="docs/assets/logo-light.svg" alt="ff3" height="180">
  </picture>
  <br>
  Firefly III cli
</h1>

<p align="center">
  <a href="https://github.com/mspoeri/fireflyiii-cli/actions/workflows/push-main.yaml"><img alt="Build" src="https://img.shields.io/github/actions/workflow/status/mspoeri/fireflyiii-cli/push-main.yaml?branch=main&amp;label=build"></a>
  <a href="docs/development.md"><img alt="Test coverage" src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fgithub.com%2Fmspoeri%2Ffireflyiii-cli%2Freleases%2Flatest%2Fdownload%2Fbadges.json&amp;query=%24.coverage&amp;label=coverage&amp;color=brightgreen"></a>
  <a href="docs/development.md#end-to-end-tests"><img alt="Tests" src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fgithub.com%2Fmspoeri%2Ffireflyiii-cli%2Freleases%2Flatest%2Fdownload%2Fbadges.json&amp;query=%24.tests&amp;label=tests&amp;color=brightgreen"></a>
  <a href=".golangci.yaml"><img alt="Lint: golangci-lint" src="https://img.shields.io/badge/lint-golangci--lint-brightgreen"></a>
  <a href="https://github.com/mspoeri/fireflyiii-cli/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/mspoeri/fireflyiii-cli?label=release"></a>
  <a href="go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/mspoeri/fireflyiii-cli"></a>
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-blue"></a>
</p>

`ff3` is a command line client for [Firefly III](https://www.firefly-iii.org/), for use in shell scripts and by AI
agents. Each operation of the Firefly III API is a command that reads and writes JSON.

```console
$ ff3 accounts list --type asset \
    | jq -r '.data[].attributes | "\(.name): \(.current_balance) \(.currency_code)"'
Checking: 14251.35 EUR
Savings: 6550.00 EUR
Credit card: -177.96 EUR
```

## Install

With [Homebrew](docs/reference.md#homebrew), on macOS and Linux:

```sh
brew install mspoeri/tap/ff3
```

Or download the program, here for Linux on `amd64`:

```sh
curl -fLo ff3 \
  https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/ff3_linux_amd64
chmod +x ff3
sudo mv ff3 /usr/local/bin/
```

On a Mac, the file is `ff3_darwin_arm64` (Apple chip) or `ff3_darwin_amd64` (Intel chip), on Linux with ARM
`ff3_linux_arm64`. There is no Windows binary. [Other ways to install](docs/reference.md#other-ways-to-install)
describes the container image and building from source.

## Connect

Create a personal access token in Firefly III (user menu, "Remote access and tokens"), then:

```sh
export FIREFLY_URL=https://firefly.example.com    # without /api
export FIREFLY_TOKEN=...
ff3 about get
```

Cron does not read your shell profile. Put both values into a [config file](docs/reference.md#config-file) and name it
in the crontab:

```text
PATH=/usr/local/bin:/usr/bin:/bin
FIREFLY_CONFIG=/home/you/.config/ff3.yaml
0 7 * * *  /home/you/bin/your-script.sh
```

Proxy variables such as `HTTPS_PROXY` are ignored.

## Usage

```sh
ff3 help                       # groups: accounts, budgets, rules, ...
ff3 help transactions          # commands of a group
ff3 help transactions store    # flags and JSON fields of a command
```

Answers go to stdout, errors to stderr. Exports and downloads are not JSON. The exit code is 0 if the request was
carried out, 1 if Firefly III refused it or did not answer, and 2 if the call was wrong and nothing was sent.

## Examples

The examples use [`jq`](https://jqlang.org/). The [scripting guide](docs/scripting.md) has more.

### Import a CSV file

This script books negative amounts as withdrawals and all others as deposits. The file name is the argument. Replace
`Checking` with the name of your asset account. Transfers between your own accounts are not recognized and are booked as
withdrawals or deposits too.

```bash
#!/usr/bin/env bash
set -euo pipefail

# date,amount,description,payee, for example 2026-12-21,-27.30,Train to the coast,Railway
jq -Rc 'split(",")
  | {date: .[0], amount: (.[1] | ltrimstr("-")), description: .[2]}
    + if .[1] | startswith("-")
      then {type: "withdrawal", source_name: "Checking", destination_name: .[3]}
      else {type: "deposit", source_name: .[3], destination_name: "Checking"} end
  | {body: {error_if_duplicate_hash: true, transactions: [.]}}' "$1" \
  | ff3 transactions store --batch \
  | jq -r 'select(.result != "ok" or .error) | "line \(.line): \(.result): \(.error)"'
```

Lines that fail are printed with the reason, for example `line 3: failed: The transaction amount must be a number.` The
other lines are booked, also those printed as `ok` because their answer could not be read. Amounts need a decimal point,
and fields must not contain commas or quotes. With `error_if_duplicate_hash`, Firefly III refuses exact copies, including
a second identical purchase on the same day.

### Set a category on search results

`--query` takes the search syntax of Firefly III. Without the last two lines, the changes are only printed. Check them
first: Firefly III ignores misspelled operators.

```sh
ff3 search transactions \
    --query 'has_no_category:true type:withdrawal description_starts:"RAILWAY"' \
  | jq -c '.data[] | select(.attributes.transactions | length == 1)
      | {path: {id}, body: {transactions: [{category_name: "Transport"}]}}' \
  | ff3 transactions update --batch \
  | jq -r '"\(.result) \(.error // .body.data.attributes.transactions[0].description)"'
```

Each change gives a line such as `ok RAILWAY 9002`. A search returns up to 50 transactions per page. The `select`
skips [split transactions](docs/scripting.md#split-transactions).

## AI agents

Set `FIREFLY_URL` and `FIREFLY_TOKEN` in the environment of the agent and copy this into `CLAUDE.md` or `AGENTS.md`:

```markdown
Use `ff3` for everything in Firefly III, never curl. Address and token are set. Never
print the token.

- `ff3 help`, `ff3 help <group>` and `ff3 help <group> <command>` show groups, commands
  and flags. Flags go before the ID.
- JSON goes in on stdin and comes out on stdout. `ff3 <group> store --print-fields` prints
  the accepted fields, also for `update`, without an ID. Lists have 50 entries per page
  (`--page`).
- Exit code 1: refused or no answer. 2: wrong call, nothing sent. The reason is on stderr.
  After a `transport` error, check whether the change was made before you repeat it.
- Book: `echo '{"transactions": [{"type": "withdrawal", "date": "2026-07-03",
  "amount": "12.50", "description": "Lunch", "source_name": "Checking",
  "destination_name": "Corner Cafe", "category_name": "Eating out"}]}' |
  ff3 transactions store`. Unknown categories and payees are created, so look up existing
  names first.
- To update a split transaction, get it first, then send its `group_title` and all splits
  with their `transaction_journal_id`. Splits you leave out are deleted.
- Totals: `ff3 insight expense-category --start 2026-07-01 --end 2026-07-31`.
  Uncategorized expenses are only in `insight expense-no-category`.
- Nothing asks for confirmation. Ask me before you delete anything, change more than ten
  entries, or use `users`, `data destroy` or `data purge`.
```

Firefly III 6.7.23 has no read-only tokens. The agent has all rights of your user, whatever the instructions say.

## Known limits

The full list is in [docs/known-limits.md](docs/known-limits.md). Points that affect your data:

- No command asks for confirmation.
- Failed requests are not repeated. After a timeout, the change may have been made.
- If an update of a split transaction contains only some of the splits, with their IDs, Firefly III
  [deletes the others](docs/scripting.md#split-transactions).
- `users update` without `role` [removes the role](docs/scripting.md#users). The API cannot restore it.

## Documentation

[Scripting guide](docs/scripting.md), [reference](docs/reference.md) (settings, error messages, batch format),
[list of all commands](cmd/internal/compose/testdata/commands.golden), [development](docs/development.md),
[maintenance](docs/maintenance.md).

This is not an official Firefly III project. [MIT license](LICENSE).
