# Known limits and surprises

`firefly` sends what you write and asks no questions. This page collects what can go wrong: first what can cost you
data, then answers that mislead, then what does not work at all. Everything was checked with Firefly III 6.7.23.

## Commands that can lose data

**`data destroy` and `data purge` delete at once.** `data destroy` deletes everything of one kind, for example all
budgets with `--objects budgets`. `data purge` permanently removes what was deleted before. Make a backup of your
Firefly III first.

**Deleting rule groups deletes their rules.** It also works the other way round: `data destroy --objects rules` deletes
the rule groups too.

**Tags with a number as their name can be mixed up.** `tags get`, `tags update` and `tags delete` first look for a tag
with the given name, and only then for the ID. So `tags delete 1` deletes the tag *named* `1` if there is one, not the
tag with the ID 1. Look first with `firefly tags get 1`. A tag with a `/` in its name can only be reached by its ID.

**Updating a transaction can delete splits.** See [Split transactions](scripting.md#split-transactions).

**Updating a user can remove their role for good.** See [Users](scripting.md#users).

**Repeating a batch can create duplicates**, above all lines with the result `unknown`. See
[Check the results](scripting.md#check-the-results).

## Answers that mislead

**Some filters are ignored:**

- `insight` commands and `data export-transactions` ignore an ID in `--accounts` that does not exist. You get the data
  of all accounts.
- `recurrences list-transaction` and `link-types list-transaction` return the transactions of all recurrences or link
  types, not only of the one you name.
- `search accounts` ignores `--limit` and `--page`.
- `search transactions` ignores an unknown or misspelled operator in `--query` and returns the transactions that match
  the rest of the query. If there is no other operator, the list is empty.
- `search count-transactions --description` only counts descriptions that match exactly.

**Some fields are accepted but change nothing.** The command reports success all the same:

- `primary` in `currencies store` and `currencies update`. Use `currencies set-primary` instead.
- `editable` in `link-types store`.
- `currency_id` and `currency_code` in `piggy-banks update`.

**Some checks tell you nothing:**

- `rules validate-action-expression` answered "valid" to every expression we tried.
- A webhook ID that does not exist gives `unauthorized: Unauthenticated.; check FIREFLY_TOKEN`, although your token is
  fine.

**Some values are not what you expect:**

- A new bill or webhook is inactive unless you send `"active": true`.
- `budgets store-limit` wants `currency_id` as a number, but `budgets get-limit` returns it as text. Convert it with
  `(.currency_id | tonumber)`, or send `currency_code` instead.
- `data export-transactions` cannot export a single day: `--end` must be later than `--start`.
- The CSV file of `data export-transactions` has a `'` in front of negative amounts, such as `'-12.50`.

## What does not work

In `firefly`:

- **No proxy.** `HTTPS_PROXY` and similar variables are ignored. A Firefly III that you can only reach through a proxy
  cannot be used.
- **One page per call.** To read a long list, use a [loop](scripting.md#read-all-pages-of-a-list).
- **No second try.** A failed request is not repeated, and a batch sends one request at a time.
- **No check of dates and required fields** before sending. Firefly III reports them.

In Firefly III 6.7.23, these commands end with a server error:

| Command | When |
| --- | --- |
| `currencies list-exchange-rates` | Always. Use `exchange-rates list` instead |
| `currencies list-available-budget` | The currency has an available budget |
| `currencies list-recurrence`, `currencies list-rule` | Any recurrence or any rule exists |
| `data export-piggies` | A piggy bank exists |
| `budgets get-limit` | The limit belongs to another budget |
| `webhooks get-single-message` | The message belongs to another webhook |

You also cannot attach a file to a recurrence: `"attachable_type": "Recurrence"` is always refused.

The evidence for these points is in section 14 of the [architecture document](architecture.md).
