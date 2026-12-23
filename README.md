# firefly: Firefly III on the command line

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="docs/assets/header-phone-dark.svg">
  <source media="(max-width: 600px)" srcset="docs/assets/header-phone.svg">
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/header-dark.svg">
  <img src="docs/assets/header.svg" width="800" alt="Pipe data in, pipe answers out. A copper pipe leads from a bank file through jq, forms the word firefly and ends in Firefly III. Below it is the same pipe as a command that prints ok for each line.">
</picture>

`firefly` is a small program for your terminal. It reads and changes the data in your
[Firefly III](https://www.firefly-iii.org/), the personal finance manager that you host yourself. You type one line, or
let a script do it.

**[Start in three steps](#start-in-three-steps)** · [Find a command](#find-a-command) ·
[Scripting guide](docs/scripting.md) · [Reference](docs/reference.md)

<p>
  <a href="#can-i-trust-it-with-my-money-data"><picture><source media="(prefers-color-scheme: dark)" srcset="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-coverage-dark.png"><img src="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-coverage.png" width="400" alt="Coverage: how much of the code the unit tests of the latest release run"></picture></a><a href="#can-i-trust-it-with-my-money-data"><picture><source media="(prefers-color-scheme: dark)" srcset="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-quality-dark.png"><img src="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-quality.png" width="400" alt="Code quality: number of lint issues in the latest release. All linters are on unless an exception is explained."></picture></a>
</p>

## What do you want to know?

Pick the question that sounds like you.

<p>
  <a href="#where-did-my-money-go-in-july"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/card-budget-dark.svg"><img src="docs/assets/card-budget.svg" width="400" alt="The budget keeper: Where did my money go in July?"></picture></a><a href="#how-do-i-add-200-bank-transactions"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/card-import-dark.svg"><img src="docs/assets/card-import.svg" width="400" alt="The importer: How do I add 200 bank transactions?"></picture></a>
  <a href="#who-saves-a-copy-while-i-sleep"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/card-night-dark.svg"><img src="docs/assets/card-night.svg" width="400" alt="The self-hoster: Who saves a copy while I sleep?"></picture></a><a href="#can-my-scripts-talk-to-firefly-iii"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/card-script-dark.svg"><img src="docs/assets/card-script.svg" width="400" alt="The scripter: Can my scripts talk to Firefly III?"></picture></a>
</p>

Good to know before you try the answers:

- Replace account names and IDs with your own.
- `firefly` answers in JSON, not in tables. The examples use [`jq`](https://jqlang.org/), a separate tool, to pick out
  the interesting parts.
- `firefly` never asks "are you sure?". A `delete` deletes at once.

### Where did my money go in July?

```sh
firefly insight expense-category --start 2026-07-01 --end 2026-07-31 \
  | jq -r '.[] | "\(.name): \(.difference_float) \(.currency_code)"'
```

```text
Eating out: -48.9 EUR
Groceries: -112.35 EUR
Transport: -38.9 EUR
```

Prefer tags, budgets or shops? `firefly help insight` lists every way to group your spending and your income.

### How do I add 200 bank transactions?

With the pipe from the picture. Say your bank gives you `bank.csv`, with date, amount, description and shop:

```text
2026-07-08,3.80,Coffee,Corner Cafe
2026-07-09,38.90,Train ticket,Railway
```

Save this as `bank.jq`. It turns each line into one request:

```jq
split(",") | {body: {error_if_duplicate_hash: true, transactions: [{
  type: "withdrawal", date: .[0], amount: .[1], description: .[2],
  source_name: "Checking", destination_name: .[3]}]}}
```

With `--batch`, `firefly` reads one request per line and reports one result per line:

```sh
jq -Rc -f bank.jq bank.csv | firefly transactions store --batch | jq -r .result
```

```text
ok
ok
```

A mistake in one line does not stop the others. Do not simply run a failed import again:
[Check the results](docs/scripting.md#check-the-results) shows how to find and correct the lines that did not work. This
simple `split` is only right for files without quotes and without commas inside a value.

### Who saves a copy while I sleep?

This saves your transactions of a year as a CSV file:

```sh
firefly data export-transactions --start 2026-01-01 --end 2026-12-31 > transactions-2026.csv
```

To save all of them at three o'clock every night, run `crontab -e` and add this line. It needs a
[config file](docs/reference.md#config-file), because cron does not know the variables of your terminal:

```text
0 3 * * * FIREFLY_CONFIG=$HOME/.config/firefly.yaml /usr/local/bin/firefly data export-transactions --start 2000-01-01 --end "$(date +\%F)" > firefly.tmp && mv firefly.tmp transactions.csv
```

If a night goes wrong, the last good file stays. It is a readable copy, not a full backup: keep backing up the database
of Firefly III too.

### Can my scripts talk to Firefly III?

Yes. JSON goes in, JSON comes out, and errors never end up in your pipe:

```sh
echo '{"transactions": [{"type": "withdrawal", "date": "2026-07-03", "amount": "12.50",
  "description": "Lunch", "source_name": "Checking", "destination_name": "Corner Cafe"}]}' \
  | firefly transactions store | jq -r '.data.id'
```

```text
5
```

That was a new transaction, and 5 is its ID. If there is no expense account "Corner Cafe" yet, Firefly III creates it.

To change something, send only what should change. This sets the category of transaction 5 and prints the whole changed
transaction:

```sh
echo '{"transactions": [{"category_name": "Eating out"}]}' | firefly transactions update 5
```

Two updates need more care, because they can lose data: [split transactions](docs/scripting.md#split-transactions) and
[users](docs/scripting.md#users). The [scripting guide](docs/scripting.md) has more recipes, and the
[exit codes](docs/reference.md#exit-codes) tell your script what went wrong.

## Start in three steps

You need a running Firefly III and a computer with Linux or macOS. `firefly` is tested with Firefly III 6.7.23.

### Install

This repository is private, so you need access to it and the [GitHub CLI](https://cli.github.com/), logged in with
`gh auth login`. Download the program for your computer:

```sh
gh release download --repo mspoeri/fireflyiii-cli --pattern firefly_darwin_arm64 --output firefly
chmod +x firefly
sudo mv firefly /usr/local/bin/
firefly version
```

| Your computer | File |
| --- | --- |
| Mac with an Apple chip | `firefly_darwin_arm64` |
| Mac with an Intel chip | `firefly_darwin_amd64` |
| Linux on Intel or AMD | `firefly_linux_amd64` |
| Linux on ARM | `firefly_linux_arm64` |

Instead of `/usr/local/bin`, you can use any directory in your `PATH`. You can also
[use a container or build it yourself](docs/reference.md#other-ways-to-install).

### Connect

`firefly` logs in with a personal access token, a long password for programs:

1. In Firefly III, open the user menu at the top right and choose "Remote access and tokens".
2. Under "Personal Access Tokens", choose "Create new token". Copy the token now, because it is shown only once.

Whoever has the token can do everything that you can do in Firefly III, so keep it secret. It is valid for up to a
year. Now try it:

```sh
export FIREFLY_URL=https://firefly.example.com    # as in your browser, without /api
export FIREFLY_TOKEN='paste the token here'
firefly about get
```

```json
{"data":{"version":"6.7.23","api_version":"6.7.23","php_version":"8.6.1","os":"Linux","driver":"pgsql"}}
```

If you see an error instead, look it up in [Error messages](docs/reference.md#error-messages).

These settings are gone when you close the terminal. To keep them, put them in a
[config file](docs/reference.md#config-file).

### Ask your first question

What are your accounts, and how much is in them?

```sh
firefly accounts list --type asset \
  | jq -r '.data[] | "\(.id) \(.attributes.name) \(.attributes.current_balance)"'
```

```text
1 Checking 1840.15
3 Savings 5200.00
```

You are in. Now go back to [the four questions](#what-do-you-want-to-know) and try yours.

## Find a command

Whatever the API of Firefly III can do, `firefly` can do: accounts, transactions, budgets, rules, exports and more. Every
command names a thing and then what to do with it: `accounts list`, `budgets get 3`, `tags delete holiday`. The built-in
help leads you there step by step:

```sh
firefly help                    # everything you can work with
firefly help accounts           # what you can do with accounts
firefly help accounts update    # the options and JSON fields of one command
```

Options go directly after the command and before an ID: `firefly accounts list-transaction --limit 5 1`.

## Can I trust it with my money data?

A fair question for any program that can change your books. The numbers in the pictures on this page come from the
checks of the latest release:

<p>
  <a href="docs/development.md#checks-and-tests"><picture><source media="(prefers-color-scheme: dark)" srcset="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-tests-dark.png"><img src="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-tests.png" width="400" alt="Tests: number of unit, integration and end-to-end tests that passed for the latest release"></picture></a><a href="cmd/internal/compose/testdata/commands.golden"><picture><source media="(prefers-color-scheme: dark)" srcset="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-commands-dark.png"><img src="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-commands.png" width="400" alt="Commands: number of commands and groups in the latest release"></picture></a>
</p>

[![Release: state of the last run on main](https://github.com/mspoeri/fireflyiii-cli/actions/workflows/push-main.yaml/badge.svg?branch=main)](https://github.com/mspoeri/fireflyiii-cli/actions/workflows/push-main.yaml)

- **It is tried on the real thing.** The end-to-end tests start a real Firefly III with a PostgreSQL database and run
  the commands against it.
- **The code is checked before every release.** Strict linting, a scan for known vulnerabilities, and unit and
  integration tests with the race detector.
- **Mistakes are caught early.** A misspelled field in your JSON is an error before anything is sent.
- **Your data stays between you and your server.** `firefly` talks to the address you give it. It has no account to
  sign up for.
- **It tells you what can go wrong.** [Known limits and surprises](docs/known-limits.md) lists every trap we found. Read
  it before you use `data destroy`, `data purge` or `tags delete`.
- **You can look inside.** The code is under the [MIT license](LICENSE), and [Development](docs/development.md) shows how
  it is built and tested.

## Read more

- [Scripting guide](docs/scripting.md): pipes, changing data safely, bulk imports, attachments
- [Reference](docs/reference.md): installation, settings, error messages, exit codes
- [Known limits and surprises](docs/known-limits.md): what can cost you data, and answers that mislead
- [Development](docs/development.md) and [maintenance](docs/maintenance.md): work on the code, upgrade the Firefly III
  version, make releases

`firefly` is an independent project. It is not made or endorsed by the makers of Firefly III.
Released under the [MIT license](LICENSE).
