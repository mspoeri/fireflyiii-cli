# Known limits

Checked with Firefly III 6.7.25.

## Commands that can lose data

`data destroy`, `data purge` and `users delete` run only with `--yes`. Back up the database first: nothing else brings
the data back. Every other command that changes data acts at once, without a question.
[`--dry-run`](reference.md#dry-run) shows what a command would change without changing it, and
[`--read-only`](reference.md#read-only-mode) refuses every command that changes something.

- `data destroy` deletes everything of one kind, for example all budgets with `--objects budgets`. With
  `--objects rules`, it also deletes the rule groups. `data purge` permanently removes what was deleted before.
- `users delete` also deletes all data of the user. Attachment files and the text of notes stay on the server.
- `rule-groups delete` also deletes the rules of the group.
- An update that contains a list can delete
  [what is missing from the list](scripting.md#change-a-list-inside-an-entry).
- With a typo in an exclusion, such as `tag_is_not:fodo`, `tools edit-transactions` changes more than intended. Look at
  the result of `--dry-run` first.
- `tools edit-transactions` does not notice what others change while it runs. It also changes a split that no longer
  matches the query. If someone adds a split between the reading and the update of a transaction, it is deleted. A title,
  tag, category or note that someone changes then is overwritten.
- After a timeout, the change may have been made. If you repeat it, you may get it twice.
  The commands of [`tools`](reference.md#tools) can be repeated safely.

## Searches and filters

- `search transactions` ignores some operators and applies others with an empty value, and can then find too much.
  `ff3` [warns](scripting.md#search-transactions) about both.
- `%` and `_` are wildcards for any text and any character in words and in most operators that search for a part of a
  text, such as `description_contains`. The query `%` finds every transaction.
- A single dash excludes the word behind it: `RAILWAY - TICKET` finds what contains "RAILWAY" and not "TICKET".
- `insight transfer-total`, `transfer-tag` and `transfer-no-tag` apply `--accounts` only to the account that receives
  the money.
- `search count-transactions --description` only counts descriptions that match exactly.

## Lists that change

`--all` fails if the list changes while it is read. Preferences, attachments, transaction links, exchange rates,
webhooks, rules and some other lists have no fixed order in the database of Firefly III. There, any edit can have this
effect.

In these cases an entry can be missing without an error:

- One entry is deleted and another one is added between two pages, or a change is undone at once.
- An entry moves to another page during a search that [counts a split several times](reference.md#whole-lists).
- Firefly III returns a page of transactions that is too short, but not empty.

## Unexpected values

- Lists and searches can return a split transaction without all of its splits. `transactions get` returns all of them.
- `transactions store` turns a time with an offset into the time zone of the server, so the day can change:
  `2026-01-31T23:30:00-05:00` is stored as `2026-02-01T04:30:00+00:00` if the server runs in UTC.
- With MariaDB and MySQL, names that differ only in case or accents are the same. If there is a tag `Fööd`, a
  transaction gets it instead of a new tag `Food`. `tools edit-transactions` refuses a name in another case, but
  notices accents only after the first change, and stops then.
- A new bill or webhook is inactive unless you send `"active": true`.
- To take a bill, a subscription or a piggy bank out of its object group, send `"object_group_title": ""` without
  `object_group_id`. Next to an ID, Firefly III ignores the empty title.
- `budgets list`, `budgets get` and `categories get` show what was spent only with both `--start` and `--end`.
- Several commands, such as `transactions list`, `accounts list-transaction` and `data export-transactions`, refuse a
  single day: `--end` must be later than `--start`. For the transactions of one day, use
  `search transactions --query date_on:2026-07-03`. It also finds opening balances and reconciliations.
- The CSV file of `data export-transactions` has a `'` in front of negative amounts, such as `'-12.50`.
- In the CSV files of `data export-transactions` and `data export-recurring`, some rows have fewer fields than the
  header. In `data export-rules`, some values are in the wrong column.

## What does not work

These commands end with a server error:

| Command | When |
| --- | --- |
| `currencies list-available-budget` | The currency has an available budget |
| `currencies list-recurrence`, `currencies list-rule` | Any recurrence or any rule exists |
| `data export-piggies` | A piggy bank exists |
| `recurrences get`, `recurrences list`, `recurrences update` | A recurrence has lost all its transactions. Delete it and store it again |

`ff3` refuses `currencies list-exchange-rates`, because Firefly III has no code for it. Use `exchange-rates list`.

A tag with a `/` in its name can only be reached by its ID, which `tags list` shows.

## One token for each address

The [keychain](reference.md#keychain) has one token for each address of Firefly III. Two config files for two users of
the same address would share it, and a command would act for the wrong user. `ff3 init` therefore asks before it
replaces another token. Answer no, and it offers to save the token in the config file.

If you reach the same Firefly III under two addresses, for example one at home and one outside, run `ff3 init` once for
each. Create another token for the second address, because Firefly III shows a token only once. The config file
then has the address of the last run. For the other one, use `--url` or `FIREFLY_URL`.
