# Scripting guide

The examples need [`jq`](https://jqlang.org/) and a working `ff3 about get`, see [Connect](../README.md#connect).
Replace names and IDs such as `Checking` and `1` with your own.

Complete scripts: [import a CSV file](#import-a-csv-file),
[book an invoice with its PDF](#book-an-invoice-with-its-pdf),
[report low balances from cron](#report-low-balances-from-cron).

- [Pick values from an answer](#pick-values-from-an-answer)
- [Read all pages of a list](#read-all-pages-of-a-list)
- [Search transactions](#search-transactions)
- [Notice errors in a pipe](#notice-errors-in-a-pipe)
- [Create entries](#create-entries)
- [Change entries](#change-entries): [lists inside an entry](#change-a-list-inside-an-entry),
  [split transactions](#split-transactions), [users](#users)
- [Many changes at once](#many-changes-at-once): [CSV import](#import-a-csv-file),
  [results](#check-the-results), [feeding one command from another](#feed-one-command-from-another)
- [Attach files](#attach-files)
- [Report low balances from cron](#report-low-balances-from-cron)

## Pick values from an answer

`ff3` prints the answer of Firefly III unchanged, as JSON. In most answers, `data` holds the entries, each with an
`id` and its values in `attributes`. For a list, `data` is an array, for a `get` a single entry:

```sh
ff3 accounts list | jq -r '.data[] | "\(.id) \(.attributes.name)"'
ff3 accounts get 1 | jq -r '.data.attributes.name'
```

A transaction consists of one or more splits. The amount and description belong to the split:

```sh
ff3 transactions list --start 2026-07-01 --end 2026-07-31 \
  | jq -r '.data[].attributes.transactions[] | "\(.date[:10]) \(.amount) \(.description)"'
```

`ff3 accounts get 1 | jq` shows a whole answer.

## Read all pages of a list

A list command returns one page, by default of 50 entries. `--limit` changes the size and `--page` selects the page.
This loop prints every transaction, one per line:

```sh
page=1
while :; do
  out=$(ff3 transactions list --page "$page") || break
  printf '%s\n' "$out" | jq -c '.data[]'
  [ "$page" -ge "$(printf '%s\n' "$out" | jq '.meta.pagination.total_pages')" ] && break
  page=$((page + 1))
done
```

In some shells, such as zsh, `echo` breaks JSON that contains `\n`. `printf` does not.

## Search transactions

`--query` takes the search syntax of Firefly III, the same as its search field:

```sh
ff3 search transactions --query 'has_no_category:true type:withdrawal' | jq '.data | length'
```

Firefly III does not report an unknown or misspelled operator. Next to other operators it is ignored, so the search
returns more transactions than intended. On its own it gives an empty list. The exit code is 0 in both cases. Look at
the result before you use it for changes.

## Notice errors in a pipe

A pipe returns the exit code of its last command, so `ff3 ... | jq ...` returns 0 even if `ff3` failed. In bash
and zsh, `pipefail` changes that:

```sh
set -o pipefail
ff3 accounts get 999 | jq '.data'
echo "exit code $?"
```

```text
error: firefly api: not found: Resource not found
exit code 1
```

Errors go to stderr, not into the pipe. For the meaning of 1 and 2, see [Exit codes](reference.md#exit-codes).

If the error contains `(the request was applied)`, the server reported success, but `ff3` cannot show the answer. A
script must not repeat such a request if it changes data, because the change would be made twice.

## Create entries

`store` reads JSON from stdin:

```sh
echo '{"name": "Savings", "type": "asset", "account_role": "savingAsset"}' | ff3 accounts store
```

It also reads files. Each file is one request, and `-` stands for stdin:

```sh
echo '{"name": "Rent"}' > rent.json
echo '{"name": "Holiday"}' > holiday.json
echo '{"name": "Gifts"}' | ff3 categories store rent.json - holiday.json | jq -r '.data.id'
```

```text
4
5
6
```

`ff3 help categories store` lists the fields you can send. Unknown and duplicate fields, values of the wrong type
and values that are not allowed are reported before anything is sent:

```sh
echo '{"nmae": "Food"}' | ff3 categories store
```

```text
error: usage error: -: invalid request: unknown fields: nmae
```

The `-` in the message is the input, here stdin.

Missing fields, wrong dates and duplicate names are reported by Firefly III. If it refuses one of several files,
`ff3` stops there: the files before it have been created, the files after it have not been sent.

## Change entries

Send only the fields that change. The others usually keep their value:

```sh
echo '{"notes": "shared with Alex"}' | ff3 accounts update 1
```

To add to the old value, read it first and send back only the field you change:

```sh
ff3 accounts get 1 \
  | jq '{notes: (.data.attributes.notes + ", since 2026")}' \
  | ff3 accounts update 1
```

`ff3 help accounts update` lists the fields you can send.

For some commands, the changed value alone is not enough:

| Command | Also send |
| --- | --- |
| `transactions update`, if the transaction has several splits | all splits, see [Split transactions](#split-transactions) |
| `rules update`, if you change `triggers` or `actions` | the whole list, see [Change a list inside an entry](#change-a-list-inside-an-entry) |
| `users update` | `role` and `blocked`, see [Users](#users) |
| `recurrences update` | `transactions`, a list with the `id` of each |
| `webhooks update` | `triggers`, `responses` and `deliveries` |

### Change a list inside an entry

Some entries contain a list, such as the triggers of a rule or the splits of a transaction. An update replaces the whole
list and deletes what you leave out. Read the list, change it, and send all of it back.

`get` returns fields that `update` refuses. `--print-fields` prints the fields that a command accepts, and sends
nothing:

```sh
ff3 categories update --print-fields
```

```json
{"color":true,"name":true,"notes":true}
```

The `jq` function `keep` uses this output. Paste the block into your terminal or at the top of your script:

```sh
KEEP='def keep($s):
  if ($s | type) == "object" and type == "object" then
    with_entries(select(.key as $k | $s | has($k)) | .key as $k | .value |= keep($s[$k]))
  elif ($s | type) == "array" and type == "array" then map(keep($s[0]))
  else . end;
def clean: del(..|nulls) | del(.. | select(. == ""));'
```

`keep($s)` keeps only the fields that the command accepts. The fields it removes keep their value on the server. This is
not verified for the object group of a budget, `original_source` of a transaction and `members` of a user group.

`clean` removes empty values, because Firefly III refuses many of them. It is used for
[split transactions](#split-transactions).

This adds a trigger to rule 1 and keeps the others:

```sh
ff3 rules get 1 \
  | jq --argjson s "$(ff3 rules update --print-fields)" "$KEEP"'
      .data.attributes | keep($s) | {triggers}
      | .triggers += [{type: "amount_more", value: "10"}]' \
  | ff3 rules update 1
```

To add an action instead, write `actions` in place of `triggers` in the last two lines of the `jq` program, and use an
action type, for example `{type: "set_description", value: "Rent"}`.

### Split transactions

> [!WARNING]
> If you send some of the splits of a transaction with their IDs, **Firefly III deletes the splits you left out**.

Find the ID of the split you want to change. The splits are not listed in the order in which they were created:

```sh
ff3 transactions get 8 \
  | jq -r '.data.attributes.transactions[] | "\(.transaction_journal_id) \(.description)"'
```

```text
9 Cheese
8 Bread
```

Change this split and send all of them back, with `KEEP` from
[Change a list inside an entry](#change-a-list-inside-an-entry):

```sh
ff3 transactions get 8 \
  | jq --argjson s "$(ff3 transactions update --print-fields)" "$KEEP"'
      .data.attributes | keep($s) | {group_title, transactions} | clean
      | .transactions |= map(if .transaction_journal_id == "8" then .description = "Rye bread" else . end)' \
  | ff3 transactions update 8
```

To give the split another category, account or budget by name, remove the old ID first. If you send both, Firefly III
takes the ID and ignores your new name:

```text
| .transactions |= map(if .transaction_journal_id == "8"
    then del(.category_id) | .category_name = "Groceries" else . end)
```

If you write the JSON by hand, send all splits, each with its `transaction_journal_id`, and the `group_title`. Without
the IDs, Firefly III reports success for a transaction with several splits but changes nothing. A transaction with a
single split needs neither the ID nor `group_title`.

### Limits of `keep` and `clean`

- Do not use `clean` on the actions of a rule. An action such as `clear_notes` has an empty `value`, and without this
  field Firefly III answers with a server error.
- `clean` also removes a value that you have emptied. Empty the field after `clean`, for example with
  `.transactions |= map(if .transaction_journal_id == "8" then .notes = "" else . end)`.
- Firefly III refuses a whole account because of `"virtual_balance": "0"`. Send only the fields you change, as in
  [Change entries](#change-entries).
- `keep` drops a field without a message if `get` and `update` use different names for it. Look at the result of `jq`
  before you send it.

### Users

> [!WARNING]
> `users update` without `role` **removes the role of the user, and the API cannot give it back**. If you do this to
> the owner, you lock yourself out of everything that needs an administrator.

Always send the current `role` and `blocked`. Without `blocked`, a blocked user is unblocked:

```sh
ff3 users get 2 \
  | jq '.data.attributes | {role, blocked, email: "new@example.com"}' \
  | ff3 users update 2
```

You cannot change a role this way: whatever `role` you send, the user keeps the one they have.

## Many changes at once

With `--batch`, a command reads NDJSON, one request per line, and writes one result per line. A mistake in one line does
not stop the others.

Each line is an object with up to three parts, depending on what the command needs:

| Part | Contains | Example |
| --- | --- | --- |
| `path` | The arguments, such as the ID | `{"path": {"id": "1"}}` |
| `query` | The flags | `{"query": {"type": "asset"}}` |
| `body` | The JSON you would otherwise pipe in | `{"body": {"name": "Food"}}` |

The names in `path` and `query` are those of the help. If the help shows a `batch query key` for a flag, use that name
in `query`, see [Batch input](reference.md#batch-input).

### Import a CSV file

`import.sh` turns each line of the file into a request. A negative amount becomes a withdrawal, any other amount a
deposit:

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

It prints every line that failed or has an error, and writes all results to `results.ndjson`:

```sh
cat > expenses.csv <<'END'
2026-07-08,-3.80,Coffee,Corner Cafe
2026-07-09,2750.00,Salary,Example Works
2026-07-10,abc,Broken line,Nobody
END
chmod +x import.sh
./import.sh expenses.csv
```

```text
error: batch failed: at least one line is not ok, see the output
line 3: failed: The transaction amount must be a number.
```

- Replace `Checking` with the name of your asset account.
- Firefly III refuses negative amounts (`The value must be more than zero.`), so the script removes the sign. Amounts
  need a decimal point, not a comma.
- `split` is only right for files without quotes and without commas inside a value.
- Transfers between your own accounts are not recognized. They are booked as withdrawals or deposits too.
- The rules of Firefly III run on the new transactions. To prevent that, add `apply_rules: false` next to
  `error_if_duplicate_hash`.

### Check the results

This prints the lines that did not work, and the `ok` lines whose answer cannot be shown:

```sh
jq -c 'select(.result != "ok" or .error) | {line, result, error}' results.ndjson
```

```json
{"line":3,"result":"failed","error":"The transaction amount must be a number."}
```

What to do depends on `result`:

| `result` | What happened | What to do |
| --- | --- | --- |
| `ok` | Firefly III accepted the line | Nothing. `body` contains its answer, or `error` says why the answer cannot be shown. Do not send the line again |
| `invalid` | The line has a mistake and was not sent | Correct it and send it again |
| `failed` | The server answered with an error | If the error says `check FIREFLY_URL`, check the address first, because another server may have answered. Otherwise correct the line and send it again. If `kind` is `server` or `unexpected`, first check whether the change was made |
| `unknown` | No answer arrived, for example because of a timeout | Check in Firefly III whether the change was made before you send it again |

Send only the corrected lines again, not the whole file, or you get duplicates. For transactions, the field
`error_if_duplicate_hash` in the example above makes Firefly III refuse an exact copy of an existing transaction. It
also refuses a copy of a transaction that you have deleted, and the second of two identical purchases on the same day.

If you stop a batch with Ctrl-C, the error is `batch interrupted: the remaining input was not read`. The line that was
being sent is reported as `unknown`. The lines after the last one in the results were not sent.

### Feed one command from another

This sets the notes of up to 50 asset accounts, the first [page](#read-all-pages-of-a-list):

```sh
ff3 accounts list --type asset \
  | jq -c '.data[] | {path: {id}, body: {notes: "checked"}}' \
  | ff3 accounts update --batch \
  | jq -r '"line \(.line): \(.result)" + if .error then ": \(.error)" else "" end'
```

Without the last two lines, the changes are only printed.

## Attach files

Create the attachment, then upload its content. To attach a receipt to transaction 1:

```sh
echo 'Total 12.50' > receipt.txt
split=$(ff3 transactions get 1 | jq -r '.data.attributes.transactions[0].transaction_journal_id')
id=$(jq -n --arg id "$split" \
  '{filename: "receipt.txt", attachable_type: "TransactionJournal", attachable_id: $id}' \
  | ff3 attachments store | jq -r '.data.id')
ff3 attachments upload "$id" receipt.txt
```

`attachable_id` is the `transaction_journal_id` of a split, not the ID of the transaction.

Firefly III decides by the content which files it takes. It refuses, for example, empty files, CSV files and gzip files
without giving a reason. The message is then `error: firefly api: rejected; the server gives no reason, ...`.

This gets the file back:

```sh
ff3 attachments download "$id" > copy.txt
```

### Book an invoice with its PDF

`book.sh` takes the amount, the description and the file:

```bash
#!/usr/bin/env bash
# ./book.sh 49.90 "Electricity July" invoice.pdf
set -euo pipefail
[ -s "$3" ] || { echo "no such file or empty: $3" >&2; exit 2; }

journal=$(jq -n --arg date "$(date +%F)" --arg amount "$1" --arg text "$2" '{transactions: [{
    type: "withdrawal", date: $date, amount: $amount, description: $text,
    source_name: "Checking", destination_name: "Power company"}]}' \
  | ff3 transactions store \
  | jq -r '.data.attributes.transactions[0].transaction_journal_id')

attachment=$(jq -n --arg id "$journal" --arg file "$(basename "$3")" \
    '{filename: $file, attachable_type: "TransactionJournal", attachable_id: $id}' \
  | ff3 attachments store | jq -r '.data.id')

ff3 attachments upload "$attachment" "$3"
```

The script checks the file first, because the transaction is already booked when the upload fails. Running the script
again would then book the invoice twice.

## Report low balances from cron

`low-balance.sh` prints the asset accounts below the limit given as argument. It reads up to 50 accounts, the first
[page](#read-all-pages-of-a-list):

```bash
#!/usr/bin/env bash
set -euo pipefail

ff3 accounts list --type asset | jq -r --argjson min "$1" '.data[].attributes
  | select((.current_balance | tonumber) < $min) | "\(.name): \(.current_balance) \(.currency_code)"'
```

Cron does not read your shell profile, so the crontab needs the path of the [config file](reference.md#config-file) and
a `PATH` that contains `ff3`. This runs the script every day at 7:00:

```text
MAILTO=you@example.com
PATH=/usr/local/bin:/usr/bin:/bin
FIREFLY_CONFIG=/home/you/.config/ff3.yaml
0 7 * * *  /home/you/bin/low-balance.sh 500
```

Cron mails the output of the script, including errors, if the computer can send mail.
