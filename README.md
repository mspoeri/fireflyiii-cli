<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo-dark.svg">
    <img src="docs/assets/logo-light.svg" alt="ff3" height="180">
  </picture>
  <br>
  ff3, a command line tool for Firefly III
</h1>

<p align="center">
  <a href="https://github.com/mspoeri/fireflyiii-cli/actions/workflows/push-main.yaml"><img alt="Build" src="https://img.shields.io/github/actions/workflow/status/mspoeri/fireflyiii-cli/push-main.yaml?branch=main&amp;label=build"></a>
  <a href="docs/development.md"><img alt="Test coverage" src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fgithub.com%2Fmspoeri%2Ffireflyiii-cli%2Freleases%2Flatest%2Fdownload%2Fbadges.json&amp;query=%24.coverage&amp;label=coverage&amp;color=brightgreen"></a>
  <a href="docs/development.md#tests"><img alt="Tests" src="https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fgithub.com%2Fmspoeri%2Ffireflyiii-cli%2Freleases%2Flatest%2Fdownload%2Fbadges.json&amp;query=%24.tests&amp;label=tests&amp;color=brightgreen"></a>
  <a href=".golangci.yaml"><img alt="Lint: golangci-lint" src="https://img.shields.io/badge/lint-golangci--lint-brightgreen"></a>
  <a href="https://github.com/mspoeri/fireflyiii-cli/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/mspoeri/fireflyiii-cli?label=release"></a>
  <a href="go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/mspoeri/fireflyiii-cli"></a>
  <a href="LICENSE"><img alt="License: AGPL-3.0-only" src="https://img.shields.io/badge/license-AGPL--3.0--only-blue"></a>
</p>

`ff3` is a command line tool for [Firefly III](https://www.firefly-iii.org/). It reads and changes accounts,
transactions, budgets, rules and other data in Firefly III, from a terminal, a script or an AI agent.

This is not an official Firefly III project. It builds on the work of
[Firefly III](https://github.com/firefly-iii/firefly-iii) by James Cole and its contributors: the commands are generated
from the official [API description](https://github.com/firefly-iii/api-docs).

## Getting started

On macOS or Linux with Homebrew (or [without it](#install)):

```sh
brew install mspoeri/tap/ff3
ff3 init
ff3 accounts list --type asset
```

`ff3 init` asks for the address of your Firefly III and for a personal access token, and prints the address of the page
where you create the token. It [saves the token](docs/reference.md#set-up) in the keychain of your system or, if that is
not possible and you agree, in the config file. The last command prints your asset accounts as JSON.

In scripts and containers, you can set [`FIREFLY_URL`](docs/reference.md#settings) and
[`FIREFLY_TOKEN`](docs/reference.md#token) instead of running `ff3 init`.

## Examples

Pick two fields of each account with [`jq`](https://jqlang.org/):

```console
$ ff3 accounts list --type asset | jq -c '.data[].attributes | {name, current_balance}'
{"name":"Checking","current_balance":"3229.40"}
{"name":"Savings","current_balance":"6550.00"}
```

> [!WARNING]
> `ff3` never asks before it changes data. A `delete` is carried out at once. Only `data destroy`, `data purge` and
> `users delete`, which delete in bulk, need `--yes`. `--dry-run` shows what a command would change, and changes nothing.

Add a category:

```sh
echo '{"name": "Holiday"}' | ff3 categories store
```

Book an expense, with the data in the file `lunch.json`:

```json
{"transactions": [{
  "type": "withdrawal", "date": "2026-07-03", "amount": "12.50",
  "description": "Lunch", "source_name": "Checking", "destination_name": "Corner Cafe"
}]}
```

```sh
ff3 transactions store lunch.json
```

The help lists all commands:

```sh
ff3 help                                 # groups: accounts, budgets, rules, ...
ff3 help transactions                    # commands of a group
ff3 help transactions store              # flags and top-level JSON fields of a command
ff3 transactions store --print-fields    # all JSON fields of a command
```

## AI agents

[Set up](#getting-started) `ff3` first. Then copy this into the instructions of the agent, for example `AGENTS.md` or
`CLAUDE.md`:

```markdown
Use `ff3` for everything in Firefly III. Address and token are set. Never print the token.

- `ff3 help`, `ff3 help <group>` and `ff3 help <group> <command>` show what exists.
- JSON goes in on stdin and comes out on stdout. Errors are on stderr.
- `--dry-run` prints what a changing command would do, and changes nothing.
- Exit code 0: done. 1: refused or no answer; check before you repeat a change. 2: wrong
  call, nothing sent.
- Before you update a transaction, read it with `ff3 transactions get`: searches and lists
  can leave out splits, and an update deletes the splits you leave out.
- To change tags, categories or notes of several transactions, use
  `ff3 tools edit-transactions`, first with `--dry-run`.
- Nothing asks for confirmation. Ask me before you delete anything, change more than ten
  entries or use `--yes`.
```

The agent has all rights of your user, because Firefly III has no read-only tokens. For an agent that should only read,
set `FIREFLY_READ_ONLY=true` in its environment: `ff3` then refuses every command that changes something. This prevents
mistakes, but an agent that has the token can get around it. The keychain does not hide the token either: every program
that runs as your user can [read it there](docs/reference.md#keychain).

For an agent that books or changes transactions, add the
[instructions in the scripting guide](docs/scripting.md#instructions-for-ai-agents).

## Install

Without Homebrew, download the program, here for Linux on `amd64`:

```sh
curl -fLo ff3 \
  https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/ff3_linux_amd64
chmod +x ff3
sudo mv ff3 /usr/local/bin/
```

The other files are `ff3_linux_arm64`, `ff3_darwin_arm64` (Mac with Apple chip) and `ff3_darwin_amd64` (Mac with Intel
chip). There is no Windows binary. You can also use the [container image](docs/reference.md#container) or
[build from source](docs/reference.md#build-from-source).

## Documentation

- [Scripting guide](docs/scripting.md): searches, CSV imports, bulk changes, cron jobs
- [Reference](docs/reference.md): settings, error messages, exit codes, batch format
- [Known limits](docs/known-limits.md): tested Firefly III version, commands that can lose data, answers that mislead
- For developers: [development](docs/development.md), [architecture](docs/architecture.md),
  [Firefly III API](docs/firefly-iii-api.md) and [releases](docs/releases.md)

Report bugs as [GitHub issues](https://github.com/mspoeri/fireflyiii-cli/issues). Support is best effort. For a security
problem, follow the [security policy](SECURITY.md) instead.

License: [AGPL-3.0-only](LICENSE), with [notices](internal/licenses/NOTICE) for the parts by others.
