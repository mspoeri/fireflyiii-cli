# Scripting guide

This page shows how to combine `firefly` with `jq` and the shell. It assumes that `firefly about get` works, as set up
in the [README](../README.md#connect).

- [Pick values from an answer](#pick-values-from-an-answer)
- [Read all pages of a list](#read-all-pages-of-a-list)
- [Notice errors in a pipe](#notice-errors-in-a-pipe)
- [Create things](#create-things)
- [Change things](#change-things), with care for [split transactions](#split-transactions) and [users](#users)
- [Many changes at once](#many-changes-at-once), for example [from a CSV file](#import-a-csv-file)
- [Attach files](#attach-files)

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

Fields that you do not send usually keep their value. So send only what should change:

```sh
echo '{"notes": "shared with Alex"}' | firefly accounts update 1
```

If the new value depends on the old one, read it first. Pick the fields you need, because `get` returns many that
`update` does not accept:

```sh
firefly accounts get 1 \
  | jq '.data.attributes | {name, iban, notes} | del(..|nulls) | .notes += ", since 2026"' \
  | firefly accounts update 1
```

`firefly help accounts update` lists the accepted fields. `del(..|nulls)` removes empty fields, because Firefly III
refuses `null` in some of them.

For some commands, the changed value alone is not enough:

| Command | Also send |
| --- | --- |
| `transactions update`, if the transaction has several splits | all splits, see [below](#split-transactions) |
| `users update` | `role` and `blocked`, see [below](#users) |
| `recurrences update` | `transactions`, a list with the `id` of each |
| `webhooks update` | `triggers`, `responses` and `deliveries` |

### Split transactions

> [!WARNING]
> If you send some of the splits of a transaction with their IDs, **Firefly III deletes the splits you left out**.

Always send all splits, each with its `transaction_journal_id`, and the `group_title`. This puts every split of
transaction 8 into the category "Groceries":

```sh
firefly transactions get 8 \
  | jq '.data.attributes | {group_title, transactions: [.transactions[]
      | {transaction_journal_id, category_name: "Groceries"}]}' \
  | firefly transactions update 8
```

To change only one split, still send the others, with nothing but their ID:

```sh
firefly transactions get 8 \
  | jq '.data.attributes | {group_title, transactions: [.transactions[]
      | {transaction_journal_id} + if .description == "Bread" then {description: "Rye bread"} else {} end]}' \
  | firefly transactions update 8
```

Without the IDs, Firefly III reports success for a transaction with several splits but changes nothing. A transaction
with a single split needs neither the ID nor `group_title`.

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

`jq` turns each line of the file into a request:

```sh
cat > expenses.csv <<'END'
2026-07-08,3.80,Coffee,Corner Cafe
2026-07-09,38.90,Train ticket,Railway
2026-07-10,abc,Broken line,Nobody
END

jq -Rc 'split(",") | {body: {error_if_duplicate_hash: true, transactions: [{type: "withdrawal",
  date: .[0], amount: .[1], description: .[2], source_name: "Checking", destination_name: .[3]}]}}' \
  expenses.csv > expenses.ndjson

firefly transactions store --batch expenses.ndjson > results.ndjson
```

```text
error: batch failed: at least one line is not ok, see the output
```

This simple `split` is only right for files without quotes and without commas inside a value.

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
`error_if_duplicate_hash` in the example above is a safety net: Firefly III then refuses an exact copy of an existing
transaction. It also refuses a copy of a transaction that you have deleted.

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

To get the file back:

```sh
firefly attachments download "$id" > copy.txt
```
