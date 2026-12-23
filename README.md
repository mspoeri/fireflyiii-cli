<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/header-dark.svg">
    <img alt="firefly: your Firefly III, from the command line" src="docs/assets/header-light.svg" width="1000">
  </picture>
</h1>

<p align="center">
  <strong>Ask your finances a question. Get the answer in your terminal.</strong><br>
  <code>firefly</code> reads and changes the data in your <a href="https://www.firefly-iii.org/">Firefly III</a>,
  the personal finance manager that you host yourself.
</p>

<p align="center">
  <a href="#install"><img alt="Get your first answer" src="docs/assets/button-install.svg" height="52"></a>
  <a href="#what-do-you-want-to-know"><img alt="Pick your question" src="docs/assets/button-examples.svg" height="52"></a>
</p>

<p align="center">
  <a href="#can-i-trust-it-with-my-money-data"><picture><source media="(prefers-color-scheme: dark)" srcset="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-coverage-dark.png"><img alt="Unit test coverage of the latest release: a jar with one light for each covered percent" src="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-coverage.png" width="408"></picture></a>
  <a href="#can-i-trust-it-with-my-money-data"><picture><source media="(prefers-color-scheme: dark)" srcset="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-quality-dark.png"><img alt="Code quality of the latest release: number of golangci-lint issues" src="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-quality.png" width="408"></picture></a>
</p>

## What do you want to know?

<p align="center">
  <a href="#where-did-my-money-go-in-july"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/card-budget-dark.svg"><img alt="The budget keeper: Where did my money go in July?" src="docs/assets/card-budget-light.svg" width="408"></picture></a>
  <a href="#how-do-i-add-200-bank-transactions"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/card-import-dark.svg"><img alt="The importer: How do I add 200 bank transactions?" src="docs/assets/card-import-light.svg" width="408"></picture></a>
  <a href="#who-saves-a-copy-while-i-sleep"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/card-nightly-dark.svg"><img alt="The self-hoster: Who saves a copy while I sleep?" src="docs/assets/card-nightly-light.svg" width="408"></picture></a>
  <a href="#can-my-scripts-talk-to-firefly-iii"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/assets/card-script-dark.svg"><img alt="The scripter: Can my scripts talk to Firefly III?" src="docs/assets/card-script-light.svg" width="408"></picture></a>
</p>

Good to know before you try the answers:

- Replace account names and IDs with your own.
- Answers are JSON, not tables. The examples use [`jq`](https://jqlang.org/), a separate tool, to pick out the
  interesting parts.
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

`firefly help insight` lists more ways to group your spending and your income, for example by tag or budget.

### How do I add 200 bank transactions?

Your bank gives you a CSV file, here `bank.csv` with date, amount, description and shop:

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

Now connect the pieces. With `--batch`, `firefly` reads one request per line and reports one result per line:

```sh
jq -Rc -f bank.jq bank.csv | firefly transactions store --batch \
  | jq -r '"line \(.line): \(.result)"'
```

```text
line 1: ok
line 2: ok
```

A mistake in one line does not stop the others. Do not simply run a failed import again:
[Check the results](docs/scripting.md#check-the-results) shows how to send only the corrected lines. This simple `split`
is only right for files without quotes and without commas inside a value.

### Who saves a copy while I sleep?

This saves your transactions of a year as a CSV file:

```sh
firefly data export-transactions --start 2026-01-01 --end 2026-12-31 > transactions.csv
```

Cron can do it every night. Run `crontab -e` and add this line for three o'clock. It replaces the old copy only if the
export worked:

```text
0 3 * * * cd "$HOME" && FIREFLY_CONFIG=.config/firefly.yaml /usr/local/bin/firefly data export-transactions --start 2000-01-01 --end 2099-12-31 > transactions.new && mv transactions.new transactions.csv
```

It needs a [config file](docs/reference.md#config-file), because cron does not know the settings of your terminal. The
copy is good for reading and analysis. It does not replace a backup of the Firefly III database.

### Can my scripts talk to Firefly III?

Yes. JSON goes in, JSON comes out, and errors never end up in your pipe. This adds a transaction and prints its ID:

```sh
echo '{"transactions": [{"type": "withdrawal", "date": "2026-07-03", "amount": "12.50",
  "description": "Lunch", "source_name": "Checking", "destination_name": "Corner Cafe"}]}' \
  | firefly transactions store | jq -r '.data.id'
```

```text
5
```

If there is no expense account "Corner Cafe" yet, Firefly III creates it.

To change something, send only what should change. This sets the category of transaction 5 and prints the whole changed
transaction:

```sh
echo '{"transactions": [{"category_name": "Eating out"}]}' | firefly transactions update 5
```

Two updates need more care, because they can lose data: [split transactions](docs/scripting.md#split-transactions) and
[users](docs/scripting.md#users). The [scripting guide](docs/scripting.md) has more recipes, and the
[exit codes](docs/reference.md#exit-codes) tell your script what went wrong.

## Install

You need a running Firefly III and a computer with Linux or macOS. `firefly` is tested with Firefly III 6.7.23.

This repository is private, so you need access to it and the [GitHub CLI](https://cli.github.com/), logged in with
`gh auth login`. Download the program for your computer:

```sh
gh release download --repo mspoeri/fireflyiii-cli --pattern firefly_darwin_arm64 --output firefly
chmod +x firefly
sudo mv firefly /usr/local/bin/
firefly version
```

`firefly_darwin_arm64` is for a Mac with an Apple chip. The other files are `firefly_darwin_amd64` (Mac with an Intel
chip), `firefly_linux_amd64` and `firefly_linux_arm64`. Instead of `/usr/local/bin`, you can use any directory in your
`PATH`.

You can also [use a container or build it yourself](docs/reference.md#other-ways-to-install).

## Connect

`firefly` logs in with a personal access token, a long password for programs:

1. In Firefly III, open the user menu at the top right and choose "Remote access and tokens".
2. Under "Personal Access Tokens", choose "Create new token". Copy the token now, because it is shown only once.

Whoever has the token can do everything that you can do in Firefly III, so keep it secret. It is valid for
up to a year. Now try it:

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

**Ask your first question.** What are your accounts, and how much is in them?

```sh
firefly accounts list --type asset \
  | jq -r '.data[] | "\(.id) \(.attributes.name) \(.attributes.current_balance)"'
```

```text
1 Checking -200.15
```

That is it, you are in. Now try [your own question](#what-do-you-want-to-know).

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

A fair question for any program that can change your books.

<p align="center">
  <a href="docs/development.md#checks-and-tests"><picture><source media="(prefers-color-scheme: dark)" srcset="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-tests-dark.png"><img alt="Number of unit tests, integration tests and end-to-end checks in the latest release" src="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-tests.png" width="408"></picture></a>
  <a href="docs/reference.md#command-line"><picture><source media="(prefers-color-scheme: dark)" srcset="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-commands-dark.png"><img alt="Number of commands and groups in the latest release. They cover the whole Firefly III API v1" src="https://github.com/mspoeri/fireflyiii-cli/releases/latest/download/badge-commands.png" width="408"></picture></a>
</p>

- **It is tried on the real thing.** Before a change is merged, end-to-end tests run the commands against a real
  Firefly III with a PostgreSQL database.
- **The code is checked.** Every change goes through golangci-lint, a vulnerability scan with govulncheck and tests with
  the race detector.
- **Typos are caught early.** A misspelled field in your JSON is an error before anything is sent.
- **Your data stays between you and your server.** `firefly` talks only to the address you give it.
- **It tells you what can go wrong.** Read [Known limits and surprises](docs/known-limits.md) before you use
  `data destroy`, `data purge` or `tags delete`.

The numbers in the pictures come from the checks of the latest release. State of the last release run:
[![Release workflow on main](https://github.com/mspoeri/fireflyiii-cli/actions/workflows/push-main.yaml/badge.svg?branch=main)](https://github.com/mspoeri/fireflyiii-cli/actions/workflows/push-main.yaml)

## Read more

- [Scripting guide](docs/scripting.md): pipes, changing data safely, bulk imports, attachments
- [Reference](docs/reference.md): installation, settings, error messages, exit codes
- [Known limits and surprises](docs/known-limits.md): what can cost you data, and answers that mislead
- [Development](docs/development.md) and [maintenance](docs/maintenance.md): work on the code, upgrade the Firefly III
  version, make releases

`firefly` is an independent project. It is not made or endorsed by the makers of Firefly III. Released under the
[MIT license](LICENSE).
