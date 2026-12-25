# Known limits

Checked with Firefly III 6.7.23.

- [Commands that can lose data](#commands-that-can-lose-data)
- [Answers that mislead](#answers-that-mislead)
- [What does not work](#what-does-not-work)

## Commands that can lose data

No command asks for confirmation.

- `data destroy` deletes everything of one kind, for example all budgets with `--objects budgets`. `data purge`
  permanently removes what was deleted before. Make a backup of your Firefly III first.
- Deleting a rule group deletes its rules. `data destroy --objects rules` also deletes the rule groups.
- `tags get`, `tags update` and `tags delete` first look for a tag with the given name, and only then for the ID. If
  there is a tag *named* `1`, `tags delete 1` deletes it and not the tag with the ID 1. Check with `ff3 tags get 1`.
  A tag with a `/` in its name can only be reached by its ID.
- An update of a transaction can delete splits, see [Split transactions](scripting.md#split-transactions).
- An update of a user can remove their role, and the API cannot give it back, see [Users](scripting.md#users).
- Repeating a batch can create duplicates, above all from lines with the result `unknown`, see
  [Check the results](scripting.md#check-the-results).

## Answers that mislead

### Ignored filters

- `insight` commands and `data export-transactions` ignore an ID in `--accounts` that does not exist. If none is
  left, you get the data of all accounts. `accounts get` shows whether an ID exists.
- `insight transfer-total`, `transfer-tag` and `transfer-no-tag` apply `--accounts` only to the account that receives
  the money.
- `recurrences list-transaction` and `link-types list-transaction` return the transactions of all recurrences or link
  types, not only of the one you name.
- `search accounts` ignores `--limit` and `--page`.
- `search transactions` ignores an unknown or misspelled operator in `--query`, see
  [Search transactions](scripting.md#search-transactions).
- `search count-transactions --description` only counts descriptions that match exactly.

### Fields without effect

The command reports success, but these fields change nothing:

- `primary` in `currencies store` and `currencies update`. Use `currencies set-primary` instead.
- `editable` in `link-types store`.
- `currency_id` and `currency_code` in `piggy-banks update`.
- `period` in `budgets store-limit` and `budgets update-limit`.
- `secret` in `webhooks update`.
- `batch_submission` in `transactions update`. It works in `transactions store`.

### Misleading checks

- `rules validate-action-expression` answers `{"valid":true}` to invalid expressions too.
- A webhook ID that does not exist gives `unauthorized: Unauthenticated.; check FIREFLY_TOKEN`, although the token
  is valid.

### Unexpected values

- A new bill or webhook is inactive unless you send `"active": true`.
- `budgets store-limit` wants `currency_id` as a number, but `budgets get-limit` returns it as text. Convert it with
  `(.currency_id | tonumber)`, or send `currency_code` instead.
- `data export-transactions` cannot export a single day: `--end` must be later than `--start`.
- The CSV file of `data export-transactions` has a `'` in front of negative amounts, such as `'-12.50`.

## What does not work

In `ff3`:

- `HTTPS_PROXY` and similar variables are ignored. A Firefly III that is only reachable through a proxy cannot be used.
- A list command returns one page. To read a long list, use a [loop](scripting.md#read-all-pages-of-a-list).
- A failed request is not repeated, and a batch sends one request at a time.
- Dates and required fields are not checked before sending. Firefly III reports them.
- A JSON answer that is damaged or over 64 MiB is not shown, although the request was carried out. See
  [Output](reference.md#output).

In Firefly III 6.7.23, these commands end with a server error:

| Command | When |
| --- | --- |
| `currencies list-exchange-rates` | Always. Use `exchange-rates list` instead |
| `currencies list-available-budget` | The currency has an available budget |
| `currencies list-recurrence`, `currencies list-rule` | Any recurrence or any rule exists |
| `data export-piggies` | A piggy bank exists |
| `budgets get-limit` | The limit belongs to another budget |
| `webhooks get-single-message` | The message belongs to another webhook |

A file cannot be attached to a recurrence: `"attachable_type": "Recurrence"` is always refused.

`ff3` refuses `object_group_title` in `accounts store` and `accounts update`, and `latitude` in `transactions store` and
`transactions update`.
