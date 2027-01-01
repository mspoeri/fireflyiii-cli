# Reference

## Command line

```text
ff3 [global flags] <group> <verb> [flags] [arguments] [inputs]
```

For example, `ff3 --timeout 1m accounts update 1 changes.json`:

| Part | In the example | Meaning |
| --- | --- | --- |
| global flags | `--timeout 1m` | [Settings](#settings) that apply to every command |
| group | `accounts` | What you work with |
| verb | `update` | What you do with it |
| flags | none | Options of this command |
| arguments | `1` | Usually an ID, a number in digits only |
| inputs | `changes.json` | Files with the data to send; `-` or nothing means stdin |

Global flags go before the group. The flags of a command may stand anywhere after the verb, also behind or between the
arguments: `ff3 accounts list-transaction 1 --limit 5`. The arguments keep their order, and the inputs come last.

What follows a flag with a value is its value, but not if it is a switch such as `--dry-run`, a global flag or `--help`,
or begins with one and `=`, as in `--query "--url=x foo"`: that is an error, because the value is missing. To search for
such a text, write `--query=--batch`. An argument such as `"1 --dry-run"` is an error too: the quotes make one argument
of the ID and the flag, and so does a variable in zsh. If the argument is meant like that, write `--` before the
arguments. Commands that change something also refuse a flag inside the value of another one, as in
`--query "{} --dry-run"` or `--query "--dry-run {}"`. If it is meant, write `--query=...`.

`list`, `get`, `store` (create), `update` and `delete` mean the same in every group. `list-<name>` lists what belongs to
one entry: `accounts list-transaction 1` lists the transactions of account 1.

### Flags

- A flag can be given once. Only a flag marked `(repeatable)` in the help takes several values; repeat it for each one:
  `--accounts 1 --accounts 2`.
- `data export-transactions --accounts` is not repeatable. It takes one list: `--accounts 1,2`.
- Write `--active` or `--active=false`, not `--active false`.
- A date in a flag or an argument is a day that exists, written as `YYYY-MM-DD`. `ff3` refuses anything else, such as
  `tomorrow` or a date with a time. The shell can [calculate a date](scripting.md#read-values). A date in a JSON body can
  have a time.
- `--start` must not be later than `--end`.
- An empty value such as `--start ''`, or one of only spaces, is an error, because Firefly III would ignore the
  filter.

### Arguments and inputs

An argument that begins with a dash needs `--` in front, because nothing after `--` is a flag. `ff3 tags get -- -x` reads
the tag `-x`. For a file whose name begins with a dash, write `./-name`.

JSON inputs are checked before anything is sent. An input may be up to 10 MiB. If a required input is missing, the
command fails; it does not wait for input from the terminal. Only [`ff3 init`](#set-up) asks for its input.

### Accepted fields

`ff3 <group> <verb> --print-fields` prints the JSON fields that a command accepts. It needs no connection, no
arguments and, unless it is in the [keychain](#keychain), no token:

```console
$ ff3 users store --print-fields
{"blocked":"boolean","blocked_code":"string, one of: email_changed","email":"string, required","role":"string, one of: demo, owner"}
```

- A value is described by its type: `string`, `integer`, `number` or `boolean`. `any` stands for a value that `ff3` does
  not describe further, such as an object with free keys. The type always comes first; later versions can add further
  parts.
- A field for an ID, such as `source_id`, takes only digits. Most are a `string`, some an `integer`. `null`, and `""` or
  `"0"` in a `string`, remove the link in many fields. Only the field `id` cannot be empty or `null`.
- `one of` lists the allowed values. `ff3` refuses any other except `null`, which the server decides on.
- `required` marks fields that a command which creates something needs. It is a hint from the API description, which can
  be wrong or incomplete: `ff3` does not check it, and the server decides. Some fields that are needed only in certain
  cases have no mark, such as the `value` of a rule trigger.
- `ff3` itself refuses an input without `role` and `blocked` in `users update`, or without `data` in
  `preferences store`, because Firefly III would lose the current values. These fields are marked too. `data` must not be
  `null`, an empty text or only spaces either.
- `ff3 help <group> <verb>` marks only the fields that `ff3` itself insists on. For `users store`, `--print-fields`
  therefore marks `email`, and the help marks nothing.
- A list contains the description of one entry. A list, or an object whose fields are shown, is never marked as
  required, even if the server needs it.

The [list of all commands](../cmd/internal/compose/testdata/commands.golden) has one line per command, with its flags
and the API route it uses. Only the group [`tools`](#tools) is not in it.

### Whole lists

A list command prints one page, by default the first 50 entries. With `--all`, it reads all pages and prints one
document with all entries:

```console
$ ff3 categories list --all | jq -c '.meta.pagination'
{"total":312,"count":312,"per_page":312,"current_page":1,"total_pages":1}
```

- The document has `data` and `meta`, but no `links` to other pages.
- `count` is the number of entries in `data`. For transactions, `total` can be higher, because Firefly III usually counts
  their splits. Some searches count a split several times, for example `has_any_tag:true` once for each tag
  and `has_attachments:true` once for each attachment. A search for a tag, such as `tag_is:food`, counts transactions.
- Without `--all` and `--page`, a list that has more entries gives a warning on stderr, also with `--limit`. The output
  on stdout is the same:

  ```text
  level=WARN msg="list is cut off" shown=50 total=312 hint="use --all for the whole list"
  ```

  `shown` and `total` count in the same way. `--log-level error` turns the warning off. A search that counts a split
  several times can give it although all entries are there.
- With `--batch` there is no warning. The scripting guide shows how to
  [find the incomplete lists](scripting.md#read-all-pages-of-a-list).
- `--limit` is the size of the pages that are read. `--all` cannot be combined with `--page` or `--batch`.
- `ff3` needs several times the size of the list in memory, for example 470 MB for a list of 66 MB.
- If the list changes while it is read, if an error occurs, or if the pages together are over 64 MiB, the command prints
  nothing and fails with exit code 1. See [Lists that change](known-limits.md#lists-that-change) for the changes that
  it cannot notice.

Commands that return a single entry have neither `--page` nor `--all`.

### IDs in reports

Firefly III ignores a wrong ID in a filter of the `insight` commands and of `data export-transactions`, and can then
return the data of everything. Before the report, `ff3` therefore [looks up](#lookups) every ID in `--accounts`,
`--budgets`, `--categories`, `--bills` and `--tags`, one after the other. It refuses the report if an entry does not
exist or an account has a type that the command ignores:

| Command | Accepted types of accounts |
| --- | --- |
| `data export-transactions` | `asset` |
| `insight expense-expense` | `asset`, `liabilities`, `expense` |
| `insight income-revenue` | `asset`, `liabilities`, `revenue` |
| All other `insight` commands | `asset`, `liabilities` |

`liabilities` are loans, debts and mortgages. `accounts get` shows the type of an account.

### Lookups

Before some requests, `ff3` reads from Firefly III what they would change or report, and refuses a request that Firefly
III would misread, or that would delete something without saying so. Examples are an update without all splits, a wrong
[ID in a report](#ids-in-reports), and `tags delete "2 weeks"` if there is no such tag, because Firefly III would delete
the tag with the ID 2. The exit code is then 1, and the request was not sent.

### Dry run

Every command that changes something accepts `--dry-run`. It checks the input and prints the request instead of sending
it, one line per request:

```console
$ echo '{"name": "Savings"}' | ff3 accounts update --dry-run 1
{"command":"accounts update","result":"planned","path":{"id":"1"},"query":{},"body":{"name":"Savings"}}
```

`path` contains the arguments, `query` the flags with their [names in the API](#batch-input), and `body` the JSON input.
Commands without JSON input have no `body`; the file of an upload is not opened. In place of the token of `cron get`,
`[cron token]` is printed.

A dry run needs no address and no token, unless the token is in the [keychain](#keychain).
[`--read-only`](#read-only-mode) allows it. It refuses every mistake in arguments, flags and JSON that a real run
refuses before it sends anything. It does not report missing settings, a missing `--yes` or a missing upload file, and
it does not ask Firefly III, so it shows neither what a [lookup](#lookups) would refuse nor what
[Firefly III reports](scripting.md#create-entries).

The group [`tools`](#tools) is the exception: its dry run reads from Firefly III, so it needs address and token, and
its output is different. The dry run of [`ff3 init`](#set-up) asks its questions and sends its tests.

### Tools

The commands of the group `tools` combine several requests of the API. They have no `--batch` and no `--print-fields`.
Their `--dry-run` reads and checks everything that a real run does, and leaves out only the change.

| Command | What it does |
| --- | --- |
| `tools edit-transactions --query <query> <changes>` | Changes the tags, the category or the note of every split that a search finds |
| `tools link-transactions --type <name> <from-id> <to-id>` | Links two transactions, for example a refund with its purchase |

#### tools edit-transactions

The command changes everything that the search finds, at once. `ff3` cannot undo the changes. The old values are only in
the output, so save it.

Look at the result of `--dry-run` first: it prints the same changes as the real run. Check that it has only the splits
you mean, because Firefly III can [read a condition in another way](known-limits.md#searches-and-filters), and `ff3`
does not notice each of these cases. A dry run cannot foresee that Firefly III refuses a change, for example a note that
gets longer than 32768 characters or more than 255 tags.

| Flag | Change |
| --- | --- |
| `--add-tag <name>` | Adds a tag, the other tags stay. Can be repeated |
| `--remove-tag <name>` | Removes a tag. Can be repeated |
| `--category <name>` | Sets the category, and creates it if it does not exist |
| `--append-note <text>` | Adds the text to the note as a new paragraph, unless it is the last one already |

`--expect <number>` protects against a search that finds more or less than in the dry run. A dry run writes the number
of splits that the search finds to stderr, unless `--log-level` is `warn` or `error`:

```text
level=INFO msg="splits found" count=3
```

With `--expect 3`, the real run changes nothing if the search finds another number. Take the number from this line and
do not count the printed lines: it can be higher, because splits that have the wanted values already get no line.
`--expect` compares only the number. It does not notice if one split leaves the result and another one enters it.

`--query` takes the same text as [`search transactions`](scripting.md#search-transactions). At least one change is
needed.

A text cannot contain `--expect`, a global flag or a switch such as `--dry-run` or `--yes`, because it is probably a
mistake in the quotes: `--query "pay --yes now"` is refused. If the text is meant like that, write
`--query="pay --yes now"`. The same goes for `--append-note` and the other flags in the table.

The command prints one line for each split that changes, here in several:

```json
{
  "amount": "3.80",
  "changes": {
    "category": {"new": "Groceries", "old": null},
    "tags": {"new": ["food", "july"], "old": ["food"]}
  },
  "command": "tools edit-transactions",
  "date": "2026-07-03T00:00:00+02:00",
  "description": "Bread",
  "id": "12",
  "journal_id": "14",
  "result": "ok"
}
```

`date` and `amount` are as Firefly III writes them. `changes` contains only what changes: `tags`, `category` or
`notes`. Splits that have the wanted values already get no line. If there is nothing to change, the command prints
nothing and ends with exit code 0, also when it is repeated without `--expect`.

| `result` | Meaning |
| --- | --- |
| `ok` | The change was made |
| `planned` | A dry run would make the change |
| `failed` | `error` has the reason, and `kind` and `fields` are as in the [batch output](#batch-output), with two more: `not-changed`, and `stored-otherwise` if the change was made, but not as planned. With every other `kind`, no change was made |
| `unknown` | The answer was lost, or it was a server error or an unexpected one. The change may have been made, so check the transaction |

What it changes:

- Only the splits that the search finds. The other splits of a transaction and all other fields stay as they are.
- The rules of Firefly III do not run. Webhooks are sent, as for every other update.
- Values are stored and printed as Firefly III changes them, for example without spaces at both ends.

When it changes nothing:

- Exit code 2: `ff3` does not know an operator of the query, Firefly III would ignore it, fail on it or misread its
  value, or a value or a quoted word is empty.
- Exit code 1: a tag or a category of the name exists only in another case, such as `Food` for `--category food`. Some
  databases of Firefly III take both for the same name, others do not. Use the spelling in the message.
- Exit code 1: the search finds another number of splits than `--expect` says, also in a dry run. The message has both
  numbers.
- Exit code 1: the search or the list of names cannot be read completely. Both are read as with [`--all`](#whole-lists).

When it stops:

- If Firefly III refuses the change of a transaction (`kind` is `rejected` or `not-found`), or a split is gone since the
  search (`not-changed`), the command goes on with the next transaction and ends with exit code 1.
- It does the same with two kinds of old [split transactions](scripting.md#split-transactions), also with the `kind`
  `not-changed`, and a dry run shows them too. If the splits have different accounts, Firefly III would give all of them
  the same one with every update, and so move money: the source account of withdrawals, the destination account of
  deposits, both of transfers. If there is no group title, Firefly III refuses every update. Correct such a transaction
  in Firefly III.
- After every other failure, it changes no further transaction. The message contains `stopped` and the number of
  transactions that are left.
- It also stops if `kind` is `stored-otherwise`. The change was made, but `error` shows a value that is not as expected,
  which a dry run cannot foresee:
  - Firefly III stored another value than the planned one. It happens with MariaDB and MySQL, see
    [Known limits](known-limits.md#unexpected-values).
  - Something else in the transaction is different, such as an account, perhaps because somebody, or a program that gets
    the webhooks, changed it at the same time.

After a failure, look at the lines, correct the cause and run the command again. It changes only what is still missing.
If another value was stored, use its spelling, or the command stops at the same place. With `--expect`, take the number
from a new dry run first, because the search can find fewer splits after the changes.

#### tools link-transactions

`tools link-transactions` takes the IDs of the transactions, as in `transactions get`. `<from-id>` is the subject of
the link: `--type Refund 12 7` means "12 (partially) refunds 7". It prints one line, here in several:

```json
{
  "command": "tools link-transactions",
  "from": {"description": "Refund shoes", "id": "12", "journal_id": "14"},
  "link_id": "3",
  "result": "ok",
  "text": "12 (partially) refunds 7",
  "to": {"description": "Shoes", "id": "7", "journal_id": "8"},
  "type": "Refund"
}
```

| `result` | Meaning |
| --- | --- |
| `ok` | The link was created |
| `unchanged` | The link was there before, `link_id` is its ID. Nothing was changed |
| `planned` | A dry run would create the link. There is no `link_id` |

- `ff3 link-types list` shows the types. The name can be in upper or lower case; if several names differ only in that,
  write it exactly.
- If a type has the same text for both directions, such as `Related`, the order of the IDs does not matter.
- Firefly III allows only one link between two transactions. If there is another one, of another type or in the opposite
  direction, the command fails and shows it. A link stays when its type is deleted, and then only its ID can be shown.
  Remove such a link with `transaction-links delete`.
- A transaction with several splits is refused, because a link belongs to one split. Link the split with
  `transaction-links store`, which takes the `transaction_journal_id` of both sides.
- The command reads the lists of link types and links as `--all` does, so it can fail with the same
  [messages](#error-messages).
- After an error, no link was created, unless the message says `the link may have been created`. In that case, run the
  command again: it creates the link only if it is missing.

### Confirmation

`data destroy`, `data purge` and `users delete` delete data in bulk and run only with `--yes`, also with `--batch`.
Without it, they fail with exit code 2 and send nothing. A dry run does not need it. No other command has this flag, and
only [`ff3 init`](#set-up) asks questions.

## Set up

`ff3 init` asks for the address of your Firefly III and for a token, tests both and saves them. The address goes into
the [config file](#config-file), the token into the [keychain](#keychain):

```console
$ ff3 init
This sets up ff3 for one Firefly III and writes /home/you/.config/ff3.yaml.

Address of Firefly III, as in the browser: firefly.example.com

Firefly III answers at https://firefly.example.com
Your token will be sent to this address. If it is wrong, stop with Ctrl-C.

Create a personal access token on this page ("Remote access and tokens" in the user menu):
  https://firefly.example.com/profile/oauth
Token (not shown):

Connected to Firefly III 6.7.23.
Waiting for the keychain; your system may ask for permission.
Saved the token in the keychain, and the address in /home/you/.config/ff3.yaml.
Try it: ff3 about get
```

Without `http://` in front of the address, `ff3` uses `https`.

`ff3` first sends a request without a token. It sends the token only if the server refuses that request as Firefly III
does. This finds a wrong address, but not a server that imitates Firefly III: read the address before you enter the
token. Paste the token only when `ff3` asks for it: what you paste earlier is visible on the screen and can
answer another question.

After a token or `keep` that you type, and after a paste that your terminal does not mark as one, `ff3` asks for a short
code. Without it, `ff3` cannot see whether more text follows, which would then answer the next question.

- If the server does not answer or reports a server error, you can save nevertheless. The next command then sends the
  token to this address, even if nothing has shown that Firefly III is there: check the address first.
- If something else answers, you cannot save. For a server that lets only requests with a token through, set the
  variables or write the file yourself.
- If the keychain cannot be used, `ff3 init` asks whether to save the token in the config file.
- Ctrl-C ends it.
- If the keychain does not answer in time while the token is being saved, or you stop `ff3 init` then, the token can
  still end up there. A message names the entry, which you can [remove](#keychain).

To change the address or the token, run `ff3 init` again. Enter takes the address in effect. If you keep the address,
you can type `keep` for the token in effect. This also moves a token from the config file or from `FIREFLY_TOKEN` to the
keychain. As long as `FIREFLY_URL` and `FIREFLY_TOKEN` are set, they still win over the file. A backup of the file can
still have the old token: delete such a token in Firefly III and create a new one.

In an existing file, only `url` and `token` change. The other settings and the comments stay, blank lines and the
indentation do not. If the file is a link, the file behind it changes. Afterwards only you can read the file. If
another line refers to `url` or `token` by a YAML alias, `ff3 init` ends before the first question, with exit code 2.

- `ff3 --config <file> init` or `FIREFLY_CONFIG` sets up another file, which need not exist yet.
- `--dry-run` asks for address and token and tests them, but saves nothing. It prints one line with the file, the
  address and the place of the token to stdout. It does not show whether the keychain can be used.
- `--timeout` applies to the tests. `--read-only` does not prevent `ff3 init`, because it changes nothing in Firefly
  III.
- `ff3 init` needs a terminal for stdin and for stderr, where the questions appear.

## Settings

| Flag | Environment variable | Name in the config file | Default | Meaning |
| --- | --- | --- | --- | --- |
| `--url` | `FIREFLY_URL` | `url` | none | Address of your Firefly III as in the browser, without `/api` |
| `--token` | `FIREFLY_TOKEN` | `token` | none | Personal access token, or `keychain`, see [Keychain](#keychain) |
| `--timeout` | `FIREFLY_TIMEOUT` | `timeout` | `30s` | See [Timeout](#timeout) |
| `--read-only` | `FIREFLY_READ_ONLY` | `read-only` | `false` | See [Read-only mode](#read-only-mode) |
| `--config` | `FIREFLY_CONFIG` | | `~/.config/ff3.yaml` | Path of the [config file](#config-file) |
| `--log-level` | `FIREFLY_LOG_LEVEL` | `log-level` | `info` | `debug`, `info`, `warn` or `error` |
| `--log-format` | `FIREFLY_LOG_FORMAT` | `log-format` | `text` | `text` or `json` |
| `--short` | `FIREFLY_VERSION_SHORT` | `short` under `version` | `false` | Only for `ff3 version`: print only the version number |

If a setting is given in several places, the flag wins, then the environment variable, then the config file. An empty
environment variable counts as not set.

### Token

Create a personal access token in the user menu of Firefly III, under "Remote access and tokens".

Prefer the config file or `FIREFLY_TOKEN` to `--token`: other users of the computer can see flags in the process list,
your shell keeps them in its history, and a token in the wrong place on the command line can appear in the error message.

`ff3` hides the token in its logs and in error messages about the answers of the server. It sends the token only to the
address in `url`, because it does not follow redirects.

A token in the config file or in `FIREFLY_TOKEN` is not tied to an address: it goes to the address in effect. If `--url`
or `FIREFLY_URL` names another server than the config file, that server gets the token of the file. Only a token in the
[keychain](#keychain) belongs to one address.

### Keychain

With `token: keychain`, which [`ff3 init`](#set-up) writes, `ff3` reads the token from the keychain of the system: the
login keychain of macOS, or on Linux a keyring that offers the Secret Service, such as GNOME Keyring. The word
`keychain` works in `FIREFLY_TOKEN` too.

- The entry has the service name `ff3` and the address of Firefly III as its account, such as
  `https://firefly.example.com`. `ff3` looks for the entry of the address that it is about to call, so the token never
  goes to another one. `http` and `https`, another port and another path are other addresses.
- There is [one token for each address](known-limits.md#one-token-for-each-address).
- `ff3` opens the keychain once for every command of Firefly III, as soon as the command line is parsed. That includes a
  [dry run](#dry-run), `--print-fields` and a change that read-only mode refuses: if the keychain cannot be used or has
  no token, they too end with exit code 2 and its message. The help and a wrong command, flag or number of arguments do
  not open it, and [`ff3 init`](#set-up) only when it needs it.
- The system can ask for a permission or for the password of the keychain. `ff3` waits one minute for the answer.
- Without a desktop session, as in cron jobs, over SSH and in containers, there is often no keychain, or it is locked.
  Use `FIREFLY_TOKEN` or a token in the config file there.

`ff3` never deletes an entry. To remove one, use the tools of the system:

```sh
# macOS
security delete-generic-password -s ff3 -a https://firefly.example.com
# Linux, with secret-tool from libsecret
secret-tool clear service ff3 username https://firefly.example.com
```

The keychain keeps the token out of the config file, and so out of backups and shared dotfiles. It does not protect it
against programs that run as your user, including AI agents: while the keychain is unlocked, they can read the entry, on
macOS without a question. The process list shows the address while `ff3` reads the keychain on macOS, but never the
token.

### Timeout

A duration with a unit, such as `30s` or `1m30s`, or `0` for no limit. It applies separately to connecting, to the TLS
handshake, to the wait for an answer and to each pause while the answer arrives. The total duration of a download is not
limited, and neither is sending an upload.

### Read-only mode

With `--read-only`, or `FIREFLY_READ_ONLY=true`, `ff3` refuses every command that changes something, before it reads the
input. That includes `cron get` and `notifications test`, which make Firefly III act:

```console
$ ff3 --read-only accounts delete 1
error: usage error: accounts delete: not allowed with --read-only, because it changes data, see 'ff3 help'
```

- It prevents mistakes. It is no protection against somebody who has the token: they can leave the setting out, or use
  the API without `ff3`. `--read-only=false` overrides the environment variable and the config file.
- A [dry run](#dry-run) and `--print-fields` are allowed.
- Some reading commands are allowed although Firefly III writes something when it answers them:
  - Almost every command stores the default of a setting that is missing, such as the page size.
    `chart get-account-overview` also stores the accounts of the front page, and `configuration get` settings of the
    whole instance.
  - `accounts get`, `bills list`, `subscriptions list`, `object-groups list` and `object-groups get` renumber the order
    of the entries. An inactive account loses its position.
  - `summary get-basic` deletes available budgets that are duplicates or whose currency has no budget limit.

## Config file

`ff3` reads its settings from the YAML file `~/.config/ff3.yaml`, if it exists. [`ff3 init`](#set-up) creates it, or you
write it yourself. The names are those of the table above:

```yaml
---
url: https://firefly.example.com
token: paste the token here
timeout: 1m
```

If the file contains your token, make it readable only for you. `ff3 init` does this itself; the other commands do not
warn about a file that others can read:

```sh
chmod 600 ~/.config/ff3.yaml
```

If `XDG_CONFIG_HOME` is set to an absolute path, the file is `ff3.yaml` in that directory instead. `--config` or
`FIREFLY_CONFIG` names another file. Only one file is read. `--config /dev/null` stands for an empty one, so that no file
has an effect.

A file that cannot be read is an error for every command, also for `ff3 help` and `ff3 init`. So is a name that `ff3`
does not know, a name without a value, and anything after a second `---`. A file that `--config` or
`FIREFLY_CONFIG` names must exist, except for `ff3 init`.

If `ff3` has no access to the directory of the default file, for example as a service that may not read home
directories, it skips the file without a message. A `read-only: true` in it then has no effect. For such a call, set
`FIREFLY_READ_ONLY=true`, or name the file with `--config`: a named file that cannot be reached is an error.

## Error messages

Only the messages that need an explanation:

| Message | What to check |
| --- | --- |
| `transport: ...` | No answer: wrong host or port, server down, or [timeout](#timeout) too short |
| `unauthorized: Unauthenticated.; check the access token` | The [token in effect](#settings) is wrong or has expired, whether it comes from `--token`, `FIREFLY_TOKEN`, the config file or the [keychain](#keychain). If the message also names an argument, such as `<id>`, that can be wrong instead: a webhook ID that does not exist, or the token of `cron get`, which is not the access token. With `--batch`, the message ends with `Unauthenticated.` in all these cases |
| `the keychain has no token for ...` | The keychain has no entry for exactly this address, see [Keychain](#keychain) |
| `cannot use the keychain: ...` | There is no keychain, it is locked, or its question was cancelled or not answered within a minute. See [Keychain](#keychain) |
| `unauthorized: This action is unauthorized.` or `forbidden` | The token is valid, but your user may not do this |
| `not found: Resource not found` | The ID does not exist. If it happens with every command, the address has a path too many, such as `/api` |
| `invalid request: ...: --accounts: the ID 9 does not exist`, or `... has the type ...` | A report would ignore this ID, see [IDs in reports](#ids-in-reports). If it says that every ID does not exist, the address has a path too many, such as `/api` |
| `request not sent, a lookup failed: ...` | `ff3` could not read what it needs [before the request](#lookups). The rest of the message has the reason |
| `redirected; check FIREFLY_URL` | Often `http` instead of `https` in the address |
| `unexpected response: the server answered in a format this command does not return` | Something other than Firefly III answered, often with a web page: the wrong address, or a login page in front of Firefly III |
| `rejected; the server gives no reason` | Only for uploads: the file is empty, or Firefly III does not accept its type |
| `server error: ...` | A failure in Firefly III. See [What does not work](known-limits.md#what-does-not-work) |
| `the list changed while its pages were read, repeat the call` | With `--all`: an entry was added, deleted or moved in the meantime. Repeat the command. If it comes every time, the number that Firefly III gives does not fit the list: read it with `--page` |
| `the server answered with another page than the requested one ...` | With `--all`: Firefly III ignores `--page` for this command. Leave out `--all` and use a `--limit` above the number of entries |
| `the list is larger than 64 MiB ...` | With `--all`: use `--page` instead, or read a shorter period. With `tools edit-transactions`: make the query narrower |
| `the answer is not a page of a list` | With `--all`: something other than Firefly III answered, or a version that does not divide this list into pages |
| `response body is not valid JSON, not shown ...` or `response too large: ...` | See [Exit codes](#exit-codes) |

If Firefly III refuses single fields, each has a line of its own:

```text
error: firefly api: rejected: This account name is already in use.
  name: This account name is already in use.
```

To see each request with its route, status and duration, use `ff3 --log-level debug ...`.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Success. With `--batch`: every line is `ok`, or `planned` in a dry run, and has no `error` |
| 1 | Firefly III refused a request or did not answer, `ff3` refused it after a [lookup](#lookups), a command of `tools` found a reason not to make the change, something else answered in its place, an answer cannot be shown, a file cannot be read, a batch line is neither `ok` nor `planned`, a batch or the wait for the keychain was interrupted, or `ff3 init` was cancelled or could not save |
| 2 | Wrong command, flag, input or setting, or no terminal for `ff3 init`. Nothing was sent |

After code 1, earlier requests of the same call may have been carried out, and the failed request too:

- If the message contains `(the request was applied)`, it was carried out, but its answer cannot be shown. Do not repeat
  a change.
- If the message says that the request was refused or not sent, such as `rejected`, `not found`, `invalid request` or
  `request not sent`, it was not.
- After an error of a command of [`tools`](#tools), no change was made, unless the message says that it may have been.
  `tools edit-transactions` can fail after some of its changes: its [output](#tools-edit-transactions) shows what
  became of each split.
- `ff3 init` changes nothing in Firefly III, and after `interrupted while waiting for the keychain` nothing was sent.
- After any other message, it may have been. Check in Firefly III before you repeat a change.

In a pipe you only see the code of the last command, see
[Notice errors in a pipe](scripting.md#notice-errors-in-a-pipe).

## Output

Stdout contains only the answer of Firefly III, the request of a [dry run](#dry-run) or the results of a command of
[`tools`](#tools). Errors, log lines and the questions of `ff3 init` go to stderr. Commands without an answer, such as
`delete`, print nothing.

`attachments download` and the `data export-*` commands write the file to stdout, unchanged. If such a command fails,
`> july.csv` leaves an empty file behind, because the shell creates it before `ff3` starts.

A JSON answer is not printed if it is over 64 MiB or not valid JSON, for example because a PHP warning stands in front
of it. The command then fails, see [Exit codes](#exit-codes). An empty answer is not an error.

## Batch input

`--batch` reads one JSON object per line, from files or stdin. Uploads, downloads and exports do not support it.
For examples, see [Many changes at once](scripting.md#many-changes-at-once).

| Key | Contains |
| --- | --- |
| `path` | The arguments, with the names in the help: `<id>` becomes `{"id": "1"}` |
| `query` | The flags, with their names in the API |
| `body` | The JSON to send |

`ff3 help <group> <verb>` shows an example line under `--batch`. Replace its values with your own. Commands that change
something show placeholders such as `<tag>` or `0000-00-00`, or the ID 999999999, which no object has. `ff3` refuses some
of these lines until you have replaced all placeholders. Each part has the fields that the API description calls
required, or another one if there are none. Firefly III can require more.

The name in the API is the name of the flag, unless the help shows a `batch query key`. In
`ff3 help insight expense-asset`, for example, `--accounts` has the line `batch query key: accounts[]`:

```sh
echo '{"query": {"start": "2026-07-01", "end": "2026-07-31", "accounts[]": [1, 2]}}' \
  | ff3 insight expense-asset --batch
```

A line is not sent if it contains an unknown name, an empty list, an empty value in `query` (or one of only spaces), or
a key that appears twice, in `body` too. A line may be up to 10 MiB. The number of lines is not limited.

With `--batch`, every argument is a file name, wherever the flag stands: `ff3 accounts update 1 --batch` reads the file
`1`, not the account. The arguments and flags of the command go into the lines. Only `--dry-run` and `--yes` stay on the
command line and apply to all of them.

Differences from a normal call:

| | Normal call | With `--batch` |
| --- | --- | --- |
| Inputs are checked | all, before the first request | each, just before it is sent |
| One input has a mistake | nothing is sent, exit code 2 | the others are sent, exit code 1 |
| Firefly III refuses one | the call stops, exit code 1 | the others are sent, exit code 1 |

In both cases, all files are checked before the first request. If one does not exist, is a directory or is a
regular file that cannot be read, nothing is sent, exit code 1. A file must therefore exist when `ff3` starts, even if
it comes after `-` in the arguments.

## Batch output

Each line that was read gives one line of output, in the same order:

```json
{"input":"-","line":1,"result":"ok","kind":"empty","body":null}
{"input":"-","line":2,"result":"invalid","kind":"invalid-request","error":"unknown fields: nmae"}
{"input":"-","line":3,"result":"failed","kind":"rejected","error":"This name is already in use.","fields":{"name":["This name is already in use."]}}
```

| Key | Contains |
| --- | --- |
| `input`, `line` | The file (`-` for stdin) and the line number |
| `result` | `ok`, `invalid`, `failed` or `unknown`, see [Check the results](scripting.md#check-the-results); `planned` for a valid line of a [dry run](#dry-run) |
| `kind` | More detail, see below |
| `body` | The answer, only if `result` is `ok` |
| `error` | The error message |
| `fields` | The messages for single fields, only if `kind` is `rejected` |

| `result` | Possible values of `kind` |
| --- | --- |
| `ok` | `json`, `binary` or `empty`: the type of the answer |
| `planned` | `dry-run` |
| `invalid` | `invalid-request` |
| `failed` | `unauthorized`, `forbidden`, `not-found`, `rejected`, `redirected`, `server`, `unexpected`, or `transport` if a [lookup](#lookups) got no answer |
| `unknown` | `transport` |

After `server` and `unexpected`, the change may have been made, unless `error` begins with `request not sent`. After the
other kinds of `failed`, it was not. If the error of `unexpected` ends with `check FIREFLY_URL`, another server may have
answered.

An `ok` line can have an `error` too, if its answer cannot be shown, see [Exit codes](#exit-codes).

## Other ways to install

### Check the download

Every release contains the checksums of its files. Download the program under its original name, because `SHA256SUMS`
lists it by that name:

```sh
url=https://github.com/mspoeri/fireflyiii-cli/releases/latest/download
curl -fLO "$url/ff3_darwin_arm64"
curl -fLO "$url/SHA256SUMS"
shasum -a 256 --check --ignore-missing SHA256SUMS
```

```text
ff3_darwin_arm64: OK
```

On Linux, use `sha256sum` instead of `shasum -a 256`. If the program was saved as `ff3`, the message is
`no file was verified`.

If you download with a browser on a Mac, macOS refuses to run the file. Remove the mark that the browser has set:
`xattr -d com.apple.quarantine ff3_darwin_arm64`. `curl` does not set it.

Then install the file as `ff3`:

```sh
chmod +x ff3_darwin_arm64
sudo mv ff3_darwin_arm64 /usr/local/bin/ff3
```

### Container

The image is `ghcr.io/mspoeri/fireflyiii-cli/ff3`, for amd64 and arm64. Pulling it needs no login.

Pass the settings as environment variables, and use `-i` if you pipe data in:

```sh
docker run --rm -e FIREFLY_URL -e FIREFLY_TOKEN ghcr.io/mspoeri/fireflyiii-cli/ff3:latest about get
echo '{"name": "Books"}' \
  | docker run --rm -i -e FIREFLY_URL -e FIREFLY_TOKEN ghcr.io/mspoeri/fireflyiii-cli/ff3:latest categories store
```

The container does not see your files, so use stdin instead of file names. `localhost` in `FIREFLY_URL` means
the container itself, not your computer. There is no keychain in the container.

### Build from source

You need Git, Make and the Go version named in [go.mod](../go.mod):

```sh
git clone https://github.com/mspoeri/fireflyiii-cli.git
cd fireflyiii-cli
make build
build/bin/ff3 version
```

## License

`ff3` is licensed under the GNU Affero General Public License, version 3 only (`AGPL-3.0-only`). `ff3 licenses` prints
the text of this license, the notice for the API description of Firefly III, from which `ff3` is generated, and the
licenses of all other software in the program. It needs no connection.
