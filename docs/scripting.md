# Scripting guide

The examples use [`jq`](https://jqlang.org/) to read and write JSON. Replace names and IDs such as `Checking` and `1`
with your own.

## Read values

List commands put the entries into `data`. Each entry has an `id` and its values in `attributes`:

```sh
ff3 accounts list --type asset | jq -r '.data[].attributes.name'
```

`get` returns a single entry:

```sh
ff3 accounts get 1 | jq -r '.data.attributes.current_balance'
```

To see everything an answer contains, use `ff3 accounts get 1 | jq`.

A transaction consists of one or more splits. The amount and the description belong to the split:

```sh
ff3 transactions list --start 2026-07-01 --end 2026-07-31 \
  | jq -c '.data[].attributes.transactions[] | {date, amount, description}'
```

Let the shell calculate dates, for example the last 30 days:

```sh
# Linux (GNU date)
ff3 transactions list --start "$(date -d '30 days ago' +%F)" --end "$(date +%F)"
# macOS
ff3 transactions list --start "$(date -v-30d +%F)" --end "$(date +%F)"
```

## Read all pages of a list

A list command returns the first 50 entries. For transactions these are usually 50 splits. If there are more, a warning
on stderr says so. `--all` returns the whole list:

```sh
ff3 transactions list --all | jq -c '.data[]'
```

If the list changes while it is read, the command prints nothing and fails. Run it again then. A few changes
[go unnoticed](known-limits.md#lists-that-change). Details are in the [reference](reference.md#whole-lists).

`--all` stops at 64 MiB. For more, read one period after the other, for example a year at a time with `--start` and
`--end`.

With [`--batch`](#many-changes-at-once) there is neither `--all` nor a warning. This prints the lines whose list is
incomplete:

```sh
ff3 accounts list-transaction --batch accounts.ndjson \
  | jq -c 'select((.body.meta.pagination.total_pages)? > 1) | {input, line}'
```

Send these lines again with a higher `limit` in `query`.

## Choose fields, or make a CSV file or a table

Name the fields you need, and `jq` leaves out the rest:

```sh
ff3 accounts list --type asset | jq '[.data[] | {id} + (.attributes | {name, current_balance})]'
```

`@csv` writes a CSV file and puts text in quotes. This writes one row per split, so the splits of a transaction have the
same ID:

```sh
ff3 transactions list --start 2026-07-01 --end 2026-07-31 --all \
  | jq -r '["id", "date", "type", "amount", "description", "category"],
      (.data[] | .id as $id | .attributes.transactions[]
        | [$id, .date[:10], .type, .amount, .description, .category_name]) | @csv' > july.csv
```

For a table in the terminal, use `@tsv` and `column`:

```sh
ff3 transactions list --start 2026-07-01 --end 2026-07-31 --all \
  | jq -r '.data[].attributes.transactions[]
      | [.date[:10], .amount, .category_name // "-", .description] | @tsv' \
  | column -t -s $'\t'
```

The `// "-"` fills empty fields. Without it, some versions of `column` move the next field into the gap.

## Search transactions

`--query` takes the same text as the search field of Firefly III:

```sh
ff3 search transactions --query 'has_no_category:true type:withdrawal'
```

`has_no_category:true` finds transactions without a category, `has_no_attachments:true` those without an attachment.
With several operators, a transaction has to match all of them.

Firefly III cannot search for a missing external URL. This finds the withdrawals without one. `--all` is needed because
`jq` filters the withdrawals only after they are read:

```sh
ff3 search transactions --all --query 'type:withdrawal' \
  | jq -c '.data[].attributes.transactions[] | select(.external_url == null)
      | {date, amount, description}'
```

Firefly III does not report these mistakes, and the search can then return more transactions than intended:

- An operator that it does not know, for example a misspelled one, is ignored.
- An operator without a value is ignored if another operator follows. With an empty variable,
  `"tag_is:$TAG type:withdrawal"` finds all withdrawals.
- An operator in front of a bracket is ignored: `tag:(a b)` searches for the words `a` and `b`.
- An operator without a value at the end, or with empty quotes as in `tag_is:""`, is applied with an empty value. Some
  then match everything: `type:withdrawal description_contains:` finds all withdrawals.
- An empty word in quotes, `""`, matches everything, or nothing with a dash in front.

`ff3` still sends the search, but writes a warning to stderr, unless `--log-level error` hides it:

```console
$ ff3 search transactions --query 'has_no_categry:true type:withdrawal' > found.json
time=2026-07-01T12:00:00.000+02:00 level=WARN msg="search operator ignored by Firefly III" operator=has_no_categry
```

A query with nothing but ignored operators gives an empty list.

Put a value with a colon in quotes, as in `description_contains:"memo:paid"`. Otherwise Firefly III takes `memo` for the
operator. `ff3` knows the operators of Firefly III 6.7.25, so it also warns about one that a newer version has added.

## Create entries

`store` reads JSON from stdin or from files:

```sh
echo '{"name": "Holiday fund", "type": "asset", "account_role": "savingAsset"}' | ff3 accounts store
ff3 transactions store lunch.json dinner.json
```

`ff3 help accounts store` lists the fields. Unknown fields and values of the wrong type are reported before anything is
sent:

```console
$ echo '{"nmae": "Food"}' | ff3 categories store
error: usage error: -: invalid request: unknown fields: nmae
```

A date whose day does not exist, such as `2026-02-30`, is also reported by `ff3` before anything is sent. Firefly III
reports duplicate names and most missing fields. `ff3` itself reports a few
[missing fields](reference.md#accepted-fields), such as `role` and `blocked` in [`users update`](#users). If Firefly III
refuses one of several files, `ff3` stops there: the files before it have been created, the files after it have not been
sent.

## Change entries

Send only the fields that change:

```sh
echo '{"notes": "shared with Alex"}' | ff3 accounts update 1
```

For some commands, the changed value alone is not enough:

| Command | Also send |
| --- | --- |
| `transactions update`, if `transactions get` shows several splits | all splits, see [Split transactions](#split-transactions) |
| `rules update`, if you change `triggers` or `actions` | the whole list, see [Change a list inside an entry](#change-a-list-inside-an-entry) |
| `users update` | `role` and `blocked`, see [Users](#users) |
| `recurrences update` | `transactions`, a list with the `id` of each, see [Recurrences](#recurrences) |
| `tags update`, if the tag has a location | `latitude`, `longitude` and `zoom_level` |
| `webhooks update` | `triggers`, `responses` and `deliveries` |

For currencies:

- To make a currency primary, use `currencies set-primary`, or send `"default": true`.
- To change the currency of a piggy bank, send `transaction_currency_id`.
- For `budgets store-limit`, send `currency_code`. `currency_id` must be a number there, but `budgets get-limit` returns
  it as text.

## Link a refund with its purchase

Find the IDs of the two transactions:

```sh
ff3 search transactions --query 'description_contains:"shoes"' \
  | jq -r '.data[] | "\(.id) \(.attributes.transactions[0] | "\(.date) \(.amount) \(.description)")"'
```

Look at the link before you create it. The first ID (`<from-id>`) is the refund, the second (`<to-id>`) the purchase:

```console
$ ff3 tools link-transactions --type Refund --dry-run 12 7 | jq -r '.result, .text, .from.description, .to.description'
planned
12 (partially) refunds 7
Refund shoes
Shoes
```

If the sentence is right, run the command without `--dry-run`:

```sh
ff3 tools link-transactions --type Refund 12 7
```

It can be repeated: if the link is there already, the `result` is `unchanged`. The [reference](reference.md#tools) has
the details.

## Notice errors in a pipe

A pipe returns the exit code of its last command, so `ff3 ... | jq ...` returns 0 even if `ff3` failed. In bash and zsh,
`pipefail` changes that:

```sh
set -o pipefail
ff3 accounts get 999 | jq '.data'
echo "exit code $?"
```

```text
error: firefly api: not found: Resource not found
exit code 1
```

Before a script repeats a failed change, it has to know whether the change was made, see
[Exit codes](reference.md#exit-codes).

## Run a script with cron

`low-balance.sh` prints the asset accounts below a limit:

```bash
#!/usr/bin/env bash
set -euo pipefail

ff3 accounts list --type asset --all \
  | jq -r --argjson limit "$1" '.data[].attributes
      | select((.current_balance | tonumber) < $limit) | "\(.name): \(.current_balance)"'
```

Cron does not read your shell profile, so the crontab sets a `PATH` that contains `ff3`. The
[config file](reference.md#config-file) `~/.config/ff3.yaml` needs no setting. This checks every day at 7:00 for less
than 500:

```text
PATH=/usr/local/bin:/usr/bin:/bin
0 7 * * *  /home/you/bin/low-balance.sh 500
```

If `ff3 init` has saved the token in the [keychain](reference.md#keychain), the job can fail: nobody is there to
unlock the keychain or to answer a question of the system. Create another token for the job, because Firefly III
shows a token only once. Write it into a second config file, for example `/home/you/.config/ff3-cron.yaml`, together
with the address. Make the file readable only for you, and add this line above the job:

```text
FIREFLY_CONFIG=/home/you/.config/ff3-cron.yaml
```

## Attach files

Create the attachment, then upload the file. This attaches `receipt.pdf` to transaction 1, which has
one split:

```sh
split=$(ff3 transactions get 1 | jq -r '.data.attributes.transactions[0].transaction_journal_id')
id=$(jq -n --arg id "$split" \
    '{filename: "receipt.pdf", attachable_type: "TransactionJournal", attachable_id: $id}' \
  | ff3 attachments store | jq -r '.data.id')
ff3 attachments upload "$id" receipt.pdf
```

`attachable_id` is the `transaction_journal_id` of a split, not the ID of the transaction. This gets the file back:

```sh
ff3 attachments download "$id" > copy.pdf
```

Firefly III refuses empty files and some types, for example CSV and gzip, without giving a reason.

## Many changes at once

With `--batch`, a command reads one request per line and writes one result per line. A mistake in one line does not stop
the others:

```console
$ cat categories.ndjson
{"body": {"name": "Travel"}}
{"body": {"name": "Gifts"}}
{"body": {"nmae": "Food"}}
$ ff3 categories store --batch categories.ndjson | jq -c '{line, result, error}'
error: batch failed: at least one line is not ok, see the output
{"line":1,"result":"ok","error":null}
{"line":2,"result":"ok","error":null}
{"line":3,"result":"invalid","error":"unknown fields: nmae"}
```

`body` holds the JSON you would otherwise send. An ID goes into `path` and flags go into `query`:

```json
{"path": {"id": "1"}, "body": {"notes": "checked"}}
{"query": {"type": "asset"}}
```

[Batch input](reference.md#batch-input) describes the format.

### Import a CSV file

`import.sh` books each line of a CSV file, negative amounts as withdrawals and all others as deposits. Replace
`Checking` with the name of your asset account:

```bash
#!/usr/bin/env bash
set -euo pipefail

# Columns: date,amount,description,payee
jq -Rc 'split(",")
  | {date: .[0], amount: (.[1] | ltrimstr("-")), description: .[2]}
    + if .[1] | startswith("-")
      then {type: "withdrawal", source_name: "Checking", destination_name: .[3]}
      else {type: "deposit", source_name: .[3], destination_name: "Checking"} end
  | {body: {error_if_duplicate_hash: true, transactions: [.]}}' "$1" \
  | ff3 transactions store --batch \
  | tee results.ndjson \
  | jq -r 'select(.result != "ok" or .error) | "line \(.line): \(.result): \(.error)"'
```

It prints the lines that did not work and writes all results to `results.ndjson`. With this `expenses.csv`:

```text
2026-07-08,-3.80,Coffee,Corner Cafe
2026-07-09,2750.00,Salary,Example Works
2026-07-10,abc,Broken line,Nobody
```

```console
$ ./import.sh expenses.csv
error: batch failed: at least one line is not ok, see the output
line 3: failed: The transaction amount must be a number.
```

- Amounts need a decimal point, and fields must not contain commas or quotes.
- Transfers between your own accounts are not recognized. They are booked as withdrawals or deposits too.
- With `error_if_duplicate_hash`, Firefly III refuses an exact copy of an existing or deleted transaction. That includes
  the second of two identical purchases on the same day.
- The rules of Firefly III run on the new transactions. To prevent that, add `apply_rules: false` next to
  `error_if_duplicate_hash`.

### Change what a search finds

`tools edit-transactions` changes the tags, the category or the note of all splits that a search finds. This finds the
withdrawals that begin with "RAILWAY" and have no category, and shows what would change:

```console
$ ff3 tools edit-transactions --dry-run \
    --query 'has_no_category:true type:withdrawal description_starts:"RAILWAY"' \
    --category Transport --add-tag train | jq -c '[.date[:10], .amount, .description, .changes.tags.new]'
["2026-07-06","49.90","RAILWAY TICKET 0815",["train"]]
["2026-07-04","5.20","RAILWAY SNACKS",["food","train"]]
```

If the list is right, run the same command without `--dry-run`. It changes all of these splits at once, and `ff3` cannot
undo that. If the list is not right, make the query narrower, for example with
`-description_contains:"SNACKS"`:

```sh
ff3 tools edit-transactions \
  --query 'has_no_category:true type:withdrawal description_starts:"RAILWAY" -description_contains:"SNACKS"' \
  --category Transport --add-tag train > changes.ndjson
```

`changes.ndjson` has the old and the new values of every split that was changed. In a
[split transaction](#split-transactions), only the splits that match change. The
[reference](reference.md#tools-edit-transactions) describes what happens after an error.

For other fields, combine `search transactions`, `transactions get` and `transactions update`, as in
[Split transactions](#split-transactions).

### Check the results

| `result` | What happened | What to do |
| --- | --- | --- |
| `ok` | Firefly III accepted the line | Do not send it again, even if it has an `error`: only the answer could not be shown |
| `invalid` | The line has a mistake and was not sent | Correct it and send it again |
| `failed` | The server answered with an error, or a [lookup](reference.md#lookups) failed | Correct the line and send it again. If `kind` is `server` or `unexpected`, first check whether the change was made, unless `error` begins with `request not sent` |
| `unknown` | No answer arrived, for example because of a timeout | Check in Firefly III whether the change was made |

Send only the corrected lines again, not the whole file, or you get duplicates.

If you stop a batch with Ctrl-C, the line that was being sent is reported as `unknown`. The lines after it were not
sent.

## Change a list inside an entry

Some entries contain a list, such as the triggers and actions of a rule. An update replaces the whole list. An account
that is missing from `accounts` in `piggy-banks update` is unlinked, and a repetition that is missing from `repetitions`
in `recurrences update` is deleted. `ff3` refuses an incomplete list only for the splits of a transaction and the
transactions of a recurrence.

So read the list, change it and send all of it back. This adds a trigger to rule 1:

```sh
ff3 rules get 1 \
  | jq '.data.attributes.triggers | map(del(.id, .order, .created_at, .updated_at))
      | {triggers: (. + [{type: "amount_more", value: "10"}])}' \
  | ff3 rules update 1
```

`del` removes fields that `get` returns and `update` refuses. `ff3 rules update --print-fields` prints the fields that
the command accepts.

### Split transactions

An update needs all splits of the transaction. Take them from `transactions get`, because lists and searches can leave
out splits.

Find the ID of the split you want to change:

```console
$ ff3 transactions get 8 | jq -c '.data.attributes.transactions[] | {transaction_journal_id, description}'
{"transaction_journal_id":"9","description":"Cheese"}
{"transaction_journal_id":"8","description":"Bread"}
```

Send the `group_title` and the IDs of all splits, and the new values for the one that changes:

```sh
ff3 transactions get 8 \
  | jq '.data.attributes | {group_title, transactions: (.transactions | map({transaction_journal_id}
      + if .transaction_journal_id == "8" then {description: "Rye bread"} else {} end))}' \
  | ff3 transactions update 8
```

The fields you do not send keep their value. If you send both an ID and a name, for example `category_id` and
`category_name`, Firefly III takes the ID and ignores the name.

To remove the location of a split, send `null` in `latitude`, `longitude` and `zoom_level`.

To delete a split, use its `transaction_journal_id`:

```sh
ff3 transaction-journals delete 9
```

### Recurrences

An update needs the `id` of every transaction of the recurrence, as `recurrences get` shows it. An entry without `id`
has one of two meanings:

- If the other entries name all transactions, it adds a new one. Firefly III then ignores changes in the other entries
  and still reports success, so send these in an update of their own.
- If they name all but one, it changes that one, for example the only transaction of a recurrence.

To delete a transaction, send the IDs of all others and nothing else. This deletes the transaction 4 of recurrence 3:

```sh
ff3 recurrences get 3 \
  | jq '{transactions: (.data.attributes.transactions | map({id} | select(.id != "4")))}' \
  | ff3 recurrences update 3
```

### Users

Always send the current `role` and `blocked`. Without them, Firefly III would remove the role, which the API cannot give
back, and unblock the user:

```sh
ff3 users get 2 \
  | jq '.data.attributes | {role, blocked, email: "new@example.com"}' \
  | ff3 users update 2
```

A role cannot be changed this way: whatever `role` you send, the user keeps the one they have.

### Keep rules in a file

`export-rules.sh` prints all rules, without the fields that `rules update` refuses. Each rule has the keys of a
[`--batch`](#many-changes-at-once) line, but is spread over several lines, so that `diff` shows single fields. The
`order` of triggers and actions is left out, because their position in the list sets it:

```bash
#!/usr/bin/env bash
set -euo pipefail

ff3 rules list --all \
  | jq '.data | sort_by(.id | tonumber) | .[]
      | {path: {id}, body: (.attributes
        | del(.created_at, .updated_at, .rule_group_title)
        | del((.triggers, .actions)[] | .id, .created_at, .updated_at, .order))}'
```

Write the rules to a file, which you can keep in Git. If the export fails, the old file stays as it is:

```sh
./export-rules.sh > rules.new && mv rules.new rules.json
```

This shows what differs between the file and the server. Lines with `<` are only in the file, lines with `>` only on the
server:

```sh
./export-rules.sh | diff rules.json -
```

Run it before you edit the file, because sending a rule overwrites what was changed on the server. Then edit the file
and send the changed rule, here rule 1:

```sh
jq -c 'select(.path.id == "1")' rules.json \
  | ff3 rules update --batch \
  | jq -r '"\(.result) \(.error // .body.data.attributes.title)"'
```

For a new rule, send only the `body` of such an entry to `rules store`, with a new `title`.

Then export the rules again. A new or moved rule can change the `order` of other rules in its group, and sending their
old entries would move them back.

`rules test` shows which transactions a rule finds, without changing them. It only knows the rule on the server, so send
a changed rule before you test it:

```sh
ff3 rules test 1 | jq -c '.data[].attributes.transactions[] | {date, amount, description}'
```

A rule with `"active": false` can be tested too, and does not run on new transactions in the meantime.

## Instructions for AI agents

The README has a [short block](../README.md#ai-agents) for every agent. Add these lines for an agent that books and
changes transactions:

```markdown
- Global flags such as `--timeout` go before the group, all others anywhere after the
  command: `ff3 accounts list-transaction 1 --limit 5`.
- `ff3 <group> store --print-fields` prints the accepted fields, also for `update`, without
  an ID.
- A list has only its first 50 entries. `--all` returns the whole list.
- Book: `echo '{"transactions": [{"type": "withdrawal", "date": "2026-07-03",
  "amount": "12.50", "description": "Lunch", "source_name": "Checking",
  "destination_name": "Corner Cafe", "category_name": "Eating out"}]}' |
  ff3 transactions store`. Unknown categories and payees are created, so look up existing
  names first.
- Before you update a transaction, read it with `ff3 transactions get`, because searches and
  lists can leave out splits. If it has several, send its `group_title` and all splits with
  their `transaction_journal_id`. Delete a split with `ff3 transaction-journals delete`.
- An update replaces a whole list, such as the `triggers` of a rule or the `accounts` of a
  piggy bank. Read the list, change it and send all of it.
- Tags, categories and notes of several transactions: `ff3 tools edit-transactions`. Run it
  with `--dry-run` first and show me the result. Only after I agree, run it with
  `--expect <count>`, the `count` of `splits found` on stderr. It can be higher than the
  number of printed lines.
- Totals: `ff3 insight expense-category --start 2026-07-01 --end 2026-07-31`.
  Uncategorized expenses are only in `insight expense-no-category`.
- Never use `users`, `data destroy` or `data purge` without asking me.
```
