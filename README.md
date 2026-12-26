# ff3: Firefly III on the command line

`ff3` reads and changes the data in your [Firefly III](https://www.firefly-iii.org/), the self-hosted personal
finance manager, from a terminal or a script. What did you spend in July, by category?

```sh
ff3 insight expense-category --start 2026-07-01 --end 2026-07-31 \
  | jq -r '.[] | "\(.name): \(.difference_float) \(.currency_code)"'
```

```text
Eating out: -48.9 EUR
Groceries: -112.35 EUR
Transport: -38.9 EUR
```

It can do whatever the API of Firefly III can do: accounts, transactions, budgets, rules, exports and more.

Before you start:

- You need a running Firefly III and a computer with Linux or macOS. `ff3` is tested with Firefly III 6.7.23.
- Answers are JSON, not tables. The examples use [`jq`](https://jqlang.org/), a separate tool, to pick out the
  interesting parts.
- `ff3` never asks "are you sure?". A `delete` deletes at once.

## Install

This repository is private, so you need access to it and the [GitHub CLI](https://cli.github.com/), logged in with
`gh auth login`. Download the program for your computer:

```sh
gh release download --repo mspoeri/fireflyiii-cli --pattern ff3_darwin_arm64 --output ff3
chmod +x ff3
sudo mv ff3 /usr/local/bin/
ff3 version
```

`ff3_darwin_arm64` is for a Mac with an Apple chip. The other files are `ff3_darwin_amd64` (Mac with an Intel
chip), `ff3_linux_amd64` and `ff3_linux_arm64`. Instead of `/usr/local/bin`, you can use any directory in your
`PATH`.

With [Homebrew](https://brew.sh/):

```sh
HOMEBREW_GITHUB_API_TOKEN=$(gh auth token) brew install mspoeri/tap/ff3
```

[Updates](docs/reference.md#homebrew) need the token too.

You can also [use a container or build it yourself](docs/reference.md#other-ways-to-install).

## Connect

`ff3` logs in with a personal access token, a long password for programs:

1. In Firefly III, open the user menu at the top right and choose "Remote access and tokens".
2. Under "Personal Access Tokens", choose "Create new token". Copy the token now, because it is shown only once.

Whoever has the token can do everything that you can do in Firefly III, so keep it secret. It is valid for
up to a year. Now try it:

```sh
export FIREFLY_URL=https://firefly.example.com    # as in your browser, without /api
export FIREFLY_TOKEN='paste the token here'
ff3 about get
```

```json
{"data":{"version":"6.7.23","api_version":"6.7.23","php_version":"8.6.1","os":"Linux","driver":"pgsql"}}
```

If you see an error instead, look it up in [Error messages](docs/reference.md#error-messages).

These settings are gone when you close the terminal. To keep them, put them in a
[config file](docs/reference.md#config-file).

## Everyday tasks

Replace the account names and IDs in these examples with your own.

**List your accounts** with their ID, name and balance:

```sh
ff3 accounts list --type asset \
  | jq -r '.data[] | "\(.id) \(.attributes.name) \(.attributes.current_balance)"'
```

```text
1 Checking -200.15
```

**Add a transaction.** `store` creates something new, from JSON that you pipe in or keep in a file:

```sh
echo '{"transactions": [{"type": "withdrawal", "date": "2026-07-03", "amount": "12.50",
  "description": "Lunch", "source_name": "Checking", "destination_name": "Corner Cafe"}]}' \
  | ff3 transactions store | jq -r '.data.id'
```

```text
5
```

The answer is the new transaction; `jq` prints its ID. If there is no expense account "Corner Cafe" yet, Firefly III
creates it.

**Change something.** Send only what should change, here the category of transaction 5. `ff3` then prints the whole
changed transaction:

```sh
echo '{"transactions": [{"category_name": "Eating out"}]}' | ff3 transactions update 5
```

Two updates need more care, because they can lose data: [split transactions](docs/scripting.md#split-transactions) and
[users](docs/scripting.md#users).

**Import many transactions.** Write one per line into a file, each inside `{"body": ...}`, and add `--batch`:

```sh
cat > july.ndjson <<'END'
{"body": {"transactions": [{"type": "withdrawal", "date": "2026-07-05", "amount": "4.20", "description": "Coffee", "source_name": "Checking", "destination_name": "Corner Cafe"}]}}
{"body": {"transactions": [{"type": "withdrawal", "date": "2026-07-06", "amount": "9.80", "description": "Bus", "source_name": "Checking", "destination_name": "City Transport"}]}}
END
ff3 transactions store --batch july.ndjson | jq -r '"line \(.line): \(.result)"'
```

```text
line 1: ok
line 2: ok
```

Do not simply run a failed import again: the lines that worked would be added twice.
[Many changes at once](docs/scripting.md#many-changes-at-once) explains what to do, and how to start from a CSV file.

**Download your transactions** as a CSV file:

```sh
ff3 data export-transactions --start 2026-07-01 --end 2026-07-31 > july.csv
```

## Find a command

Every command names a thing and then what to do with it: `accounts list`, `budgets get 3`, `tags delete holiday`. The
built-in help leads you there step by step:

```sh
ff3 help                    # everything you can work with
ff3 help accounts           # what you can do with accounts
ff3 help accounts update    # the options and JSON fields of one command
```

Options go directly after the command and before an ID: `ff3 accounts list-transaction --limit 5 1`.

## Read more

- [Scripting guide](docs/scripting.md): pipes, changing data safely, bulk imports, attachments
- [Reference](docs/reference.md): installation, settings, error messages, exit codes
- [Known limits and surprises](docs/known-limits.md): read this before you use `data destroy`, `data purge` or
  `tags delete`
- [Development](docs/development.md) and [maintenance](docs/maintenance.md): work on the code, upgrade the Firefly III
  version, make releases

Released under the [MIT license](LICENSE).
