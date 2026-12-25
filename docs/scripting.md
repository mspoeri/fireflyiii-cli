# Scripting guide

This page shows how to combine `firefly` with `jq` and the shell. It assumes that `firefly about get` works, as set up
in the [README](../README.md#connect).

- [Pick values from an answer](#pick-values-from-an-answer)
- [Read all pages of a list](#read-all-pages-of-a-list)
- [Search transactions](#search-transactions)
- [Notice errors in a pipe](#notice-errors-in-a-pipe)
- [Create things](#create-things)
- [Change things](#change-things)
  - [Change one entry of a list](#change-one-entry-of-a-list)
  - [Split transactions](#split-transactions)
  - [Users](#users)
- [Many changes at once](#many-changes-at-once), for example [from a CSV file](#import-a-csv-file)
- [Attach files](#attach-files)
- [Report low balances from cron](#report-low-balances-from-cron)

## Pick values from an answer

`firefly` prints the answer of Firefly III unchanged, as JSON. Most answers have the same shape: the things you asked
for are in `data`, and each has an `id` and its values in `attributes`.

A list has several entries in `data`, a `get` has one:

```sh
firefly accounts list | jq -r '.data[] | "\(.id) \(.attributes.name)"'
firefly accounts get 1 | jq -r '.data.attributes.name'
```

A transaction has one level more. It consists of one or more splits, and the amount and description belong to the
split:

```sh
firefly transactions list --start 2026-07-01 --end 2026-07-31 \
  | jq -r '.data[].attributes.transactions[] | "\(.date[:10]) \(.amount) \(.description)"'
```

If you are unsure what an answer contains, look at it with `firefly accounts get 1 | jq`.

## Read all pages of a list

A list command returns one page of 50 entries. `--limit` changes the size and `--page` selects the page. This loop
prints every transaction, one per line:

```sh
page=1
while :; do
  out=$(firefly transactions list --page "$page") || break
  printf '%s\n' "$out" | jq -c '.data[]'
  [ "$page" -ge "$(printf '%s\n' "$out" | jq '.meta.pagination.total_pages')" ] && break
  page=$((page + 1))
done
```

Use `printf` as shown, not `echo`. In some shells, such as zsh on macOS, `echo` breaks JSON that contains `\n`.

## Search transactions

`--query` takes the search syntax of Firefly III, the same as its search field:

```sh
firefly search transactions --query 'has_no_category:true type:withdrawal' | jq '.data | length'
```

Firefly III does not report an unknown or misspelled operator. Next to other operators it is ignored, so the search
returns more transactions than intended. On its own it returns an empty list. The exit code is 0 in both cases. Look at
the result before you use it for changes.

## Notice errors in a pipe

`firefly` ends with exit code 0 if all went well, and with 1 or 2 if not. In a pipe, however, the shell only reports the
last command, so `firefly ... | jq ...` looks successful even if `firefly` failed. In bash and zsh, one line at the top
of your script changes that:

```sh
set -o pipefail
firefly accounts get 999 | jq '.data'
echo "exit code $?"
```

```text
error: firefly api: not found: Resource not found
exit code 1
```

Errors go to standard error, never into the pipe. [Exit codes](reference.md#exit-codes) lists what 1 and 2 mean.

## Create things

`store` reads JSON from standard input:

```sh
echo '{"name": "Savings", "type": "asset", "account_role": "savingAsset"}' | firefly accounts store
```

It also reads files. Each file is one request, and `-` stands for standard input:

```sh
echo '{"name": "Rent"}' > rent.json
echo '{"name": "Holiday"}' > holiday.json
echo '{"name": "Gifts"}' | firefly categories store rent.json - holiday.json | jq -r '.data.id'
```

```text
4
5
6
```

`firefly help categories store` lists the fields you can send. A misspelled field, a field that appears twice, a value
of the wrong type or a value that is not allowed is found before anything is sent:

```sh
echo '{"nmae": "Food"}' | firefly categories store
```

```text
error: usage error: -: invalid request: unknown fields: nmae
```

The `-` in this message means that the mistake is in the standard input.

Only Firefly III itself notices missing fields, wrong dates and duplicate names. If it refuses one of several files,
`firefly` stops there: what came before has been created, what comes after has not been sent.

## Change things

**To set a new value**, send only what should change. Fields that you do not send usually keep their value:

```sh
echo '{"notes": "shared with Alex"}' | firefly accounts update 1
```

**To build on the old value**, read it first and send back only the field you change:

```sh
firefly accounts get 1 \
  | jq '{notes: (.data.attributes.notes + ", since 2026")}' \
  | firefly accounts update 1
```

`firefly help accounts update` lists the fields you can send.

For some commands, the changed value alone is not enough:

| Command | Also send |
| --- | --- |
| `transactions update`, if the transaction has several splits | all splits, see [below](#split-transactions) |
| `rules update`, if you change `triggers` or `actions` | the whole list, see [below](#change-one-entry-of-a-list) |
| `users update` | `role` and `blocked`, see [below](#users) |
| `recurrences update` | `transactions`, a list with the `id` of each |
| `webhooks update` | `triggers`, `responses` and `deliveries` |

### Change one entry of a list

Some things contain a list, such as the triggers of a rule or the splits of a transaction. Firefly III replaces the
whole list: entries that you leave out are deleted. So read the list, change it, and send all of it back.

There is one obstacle: `get` returns fields that `update` refuses. `--print-fields` prints the fields that a command
accepts, and sends nothing:

```sh
firefly categories update --print-fields
```

```json
{"color":true,"name":true,"notes":true}
```

You do not need to read this yourself. It is made for these two `jq` functions. Paste the block once into your terminal
or at the top of your script:

```sh
KEEP='def keep($s):
  if ($s | type) == "object" and type == "object" then
    with_entries(select(.key as $k | $s | has($k)) | .key as $k | .value |= keep($s[$k]))
  elif ($s | type) == "array" and type == "array" then map(keep($s[0]))
  else . end;
def clean: del(..|nulls) | del(.. | select(. == ""));'
```

`keep($s)` keeps only the fields that the command accepts. In our tests, the fields it removes kept their value on the
server. Not tested: the object group of a budget, `original_source` of a transaction and `members` of a user group.

`clean` removes empty values, because Firefly III refuses many of them; the next section uses
it.

This adds a trigger to rule 1 and keeps the others:

```sh
firefly rules get 1 \
  | jq --argjson s "$(firefly rules update --print-fields)" "$KEEP"'
      .data.attributes | keep($s) | {triggers}
      | .triggers += [{type: "amount_more", value: "10"}]' \
  | firefly rules update 1
```

To add an action instead, write `actions` in place of `triggers` in the last two lines of the `jq` program, and use an
action type, for example `{type: "set_description", value: "Rent"}`.

### Split transactions

> [!WARNING]
> If you send some of the splits of a transaction with their IDs, **Firefly III deletes the splits you left out**.

First find the ID of the split you want to change. Do not go by its position, because the splits do not come in the
order in which they were created:

```sh
firefly transactions get 8 \
  | jq -r '.data.attributes.transactions[] | "\(.transaction_journal_id) \(.description)"'
```

```text
9 Cheese
8 Bread
```

Then change this split and send all of them back, with `KEEP` from [above](#change-one-entry-of-a-list):

```sh
firefly transactions get 8 \
  | jq --argjson s "$(firefly transactions update --print-fields)" "$KEEP"'
      .data.attributes | keep($s) | {group_title, transactions} | clean
      | .transactions |= map(if .transaction_journal_id == "8" then .description = "Rye bread" else . end)' \
  | firefly transactions update 8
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

### What these functions do not solve

`keep` and `clean` only remove what would be refused. They do not check whether your change makes sense, and:

- **Emptying a field** does not work before `clean`, which removes the empty value. Set it after `clean`, for example
  `.transactions |= map(if .transaction_journal_id == "8" then .notes = "" else . end)`.
- **Whole accounts** are refused because of `"virtual_balance": "0"`. Send only the fields you change, as at the top of
  this section.
- **Not every answer matches.** The functions fit where `get` and `update` use the same names. A field with another name
  is dropped without a message. Look at the result of `jq` before you send it.

### Users

> [!WARNING]
> `users update` without `role` **removes the role of the user, and the API cannot give it back**. If you do this to
> the owner, you lock yourself out of everything that needs an administrator.

Always send the current `role` and `blocked`. Without `blocked`, a blocked user is unblocked:

```sh
firefly users get 2 \
  | jq '.data.attributes | {role, blocked, email: "new@example.com"}' \
  | firefly users update 2
```

You cannot change a role this way: whatever `role` you send, the user keeps the one they have.

## Many changes at once

With `--batch`, a command reads one request per line and reports one result per line. A mistake in one line does not
stop the others. (JSON with one value per line is also called NDJSON.)

Each line is an object with up to three parts. Leave out what the command does not need:

| Part | Contains | Example |
| --- | --- | --- |
| `path` | The arguments, such as the ID | `{"path": {"id": "1"}}` |
| `query` | The options | `{"query": {"type": "asset"}}` |
| `body` | The JSON you would otherwise pipe in | `{"body": {"name": "Food"}}` |

The names in `path` and `query` are those of the help. If the help shows a `batch query key` for an option, use that
name in `query`. [Batch input](reference.md#batch-input) has an example.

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
  | firefly transactions store --batch \
  | tee results.ndjson \
  | jq -r 'select(.result != "ok") | "line \(.line): \(.error)"'
```

It prints the lines that failed and writes all results to `results.ndjson`:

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
line 3: The transaction amount must be a number.
```

- Replace `Checking` with the name of your asset account.
- Firefly III refuses negative amounts (`The value must be more than zero.`), so the script removes the sign. Amounts
  need a decimal point, not a comma.
- `split` is only right for files without quotes and without commas inside a value.
- Transfers between your own accounts are not recognized. They are booked as withdrawals or deposits too.
- The rules of Firefly III run on the new transactions. To prevent that, add `apply_rules: false` next to
  `error_if_duplicate_hash`.

### Check the results

Look at the lines that did not work:

```sh
jq -c 'select(.result != "ok") | {line, result, error}' results.ndjson
```

```json
{"line":3,"result":"failed","error":"The transaction amount must be a number."}
```

What to do depends on `result`:

| `result` | What happened | What to do |
| --- | --- | --- |
| `ok` | Firefly III accepted the line | Nothing. `body` contains its answer |
| `invalid` | The line has a mistake and was not sent | Correct it and send it again |
| `failed` | The server answered with an error | If the error says `check FIREFLY_URL`, check the address first: probably another server answered. Otherwise correct the line and send it again. If `kind` is `server` or `unexpected`, first check whether the change was made |
| `unknown` | No answer arrived, for example because of a timeout | **Check in Firefly III whether the change was made** before you send it again |

Send only the corrected lines again, not the whole file, or you get duplicates. For transactions, the field
`error_if_duplicate_hash` in the example above makes Firefly III refuse an exact copy of an existing transaction. It also
refuses a copy of a transaction that you have deleted, and the second of two identical purchases on the same day.

If you stop a batch with Ctrl-C, the error is `batch interrupted: the remaining input was not read`. The line that was
being sent is reported as `unknown`. The lines after the last one in the results were not sent.

### Use one command to feed another

This sets the notes of all asset accounts (up to 50, the first [page](#read-all-pages-of-a-list)):

```sh
firefly accounts list --type asset \
  | jq -c '.data[] | {path: {id}, body: {notes: "checked"}}' \
  | firefly accounts update --batch \
  | jq -r '"line \(.line): \(.result)"'
```

Run it without the last two lines first, to see what would be sent.

## Attach files

An attachment takes two steps: create it, then upload the content. To attach a receipt to transaction 1:

```sh
echo 'Total 12.50' > receipt.txt
split=$(firefly transactions get 1 | jq -r '.data.attributes.transactions[0].transaction_journal_id')
id=$(jq -n --arg id "$split" \
  '{filename: "receipt.txt", attachable_type: "TransactionJournal", attachable_id: $id}' \
  | firefly attachments store | jq -r '.data.id')
firefly attachments upload "$id" receipt.txt
```

The ID to use is the `transaction_journal_id` of a split, not the ID of the transaction.

Firefly III decides by the content which files it takes. It refuses empty files, CSV and gzip files, for example, and
does not say why. You then see `error: firefly api: rejected; the server gives no reason, ...`.

`book.sh` books an invoice and attaches the PDF:

```bash
#!/usr/bin/env bash
# ./book.sh 49.90 "Electricity July" invoice.pdf
set -euo pipefail
[ -s "$3" ] || { echo "no such file or empty: $3" >&2; exit 2; }

journal=$(jq -n --arg date "$(date +%F)" --arg amount "$1" --arg text "$2" '{transactions: [{
    type: "withdrawal", date: $date, amount: $amount, description: $text,
    source_name: "Checking", destination_name: "Power company"}]}' \
  | firefly transactions store \
  | jq -r '.data.attributes.transactions[0].transaction_journal_id')

attachment=$(jq -n --arg id "$journal" --arg file "$(basename "$3")" \
    '{filename: $file, attachable_type: "TransactionJournal", attachable_id: $id}' \
  | firefly attachments store | jq -r '.data.id')

firefly attachments upload "$attachment" "$3"
```

The script checks the file first, because the transaction is already booked when the upload fails. Running it again
then books the invoice twice.

To get a file back:

```sh
firefly attachments download "$id" > copy.txt
```

## Report low balances from cron

`low-balance.sh` prints the asset accounts below the limit given as argument (up to 50, the first
[page](#read-all-pages-of-a-list)):

```bash
#!/usr/bin/env bash
set -euo pipefail

firefly accounts list --type asset | jq -r --argjson min "$1" '.data[].attributes
  | select((.current_balance | tonumber) < $min) | "\(.name): \(.current_balance) \(.currency_code)"'
```

Cron does not read your shell profile, so the crontab needs the path of the [config file](reference.md#config-file) and
a `PATH` that contains `firefly`. This runs the script every day at 7:00:

```text
MAILTO=you@example.com
PATH=/usr/local/bin:/usr/bin:/bin
FIREFLY_CONFIG=/home/you/.config/firefly.yaml
0 7 * * *  /home/you/bin/low-balance.sh 500
```

Cron mails the output of the script, including errors, if the computer can send mail.
