# Known limits

Checked with Firefly III 6.7.25.

## Commands that can lose data

`data destroy`, `data purge` and `users delete` run only with `--yes`. Every other command that changes data acts at
once, without a question. [`--dry-run`](reference.md#dry-run) shows what a command would change without changing it, and
[`--read-only`](reference.md#read-only-mode) refuses every command that changes something.

- `data destroy` deletes everything of one kind, for example all budgets with `--objects budgets`. `data purge`
  permanently removes what was deleted before. Make a backup of your Firefly III first.
- `users delete` also deletes all data of the user. Only a backup of the database brings it back. Attachment files and
  the text of notes stay on the server.
- Deleting a rule group deletes its rules. `data destroy --objects rules` also deletes the rule groups.
- An update of a transaction can delete [splits](scripting.md#split-transactions).
- `recurrences update` replaces the list of transactions: it deletes every transaction that is not in your list with its
  right `id`. An entry with the `id` `"0"`, or with one that does not exist, can count as a new transaction. If it is
  incomplete, the update fails after the others are deleted. If none is left, `recurrences get` and `recurrences list`
  fail until you delete the recurrence. An entry [without `id`](scripting.md#change-entries) deletes nothing. If your
  list names all transactions but one, an entry with a wrong `id` changes that one.
- `users update` with `"role": null` removes the [role](scripting.md#users), and the API cannot give it back.
- `preferences store` with `null`, an empty text or only spaces as `data` deletes the preference of that name. Firefly
  III can create it again with its default value. `language` and `locale` are not deleted: the command ends with a server
  error, and they keep their value.
- `tags get`, `tags update` and `tags delete` look for the name first and then for the ID. If there is a tag *named*
  `1`, `tags delete 1` deletes it and not the tag with the ID 1. If there is no tag with the name, Firefly III takes the
  number at its start for the ID: without a tag `2 weeks holiday`, `tags delete "2 weeks holiday"` deletes the tag with
  the ID 2. Use the ID to change or delete a tag, `tags list` shows it. A tag with a `/` in its name can only be reached
  by its ID.
- `preferences get` and `preferences update` do the same: without a preference `2x`, `preferences update 2x` changes the
  preference with the ID 2. `preferences list` shows the names.
- After a timeout, the change may have been made. If you repeat it, you may get it twice.
  The commands of [`tools`](reference.md#tools) can be repeated safely.
- `tools edit-transactions` changes everything that its query finds. It refuses a query with an ignored operator or an
  empty value, but it cannot see that a value [has no effect](#ignored-filters). Look at the result of `--dry-run`
  first.
- The search of `tools edit-transactions` runs once at the start: a split that no longer matches when its turn comes is
  changed all the same.
- `tools edit-transactions` reads a transaction and then updates it. A split that someone adds in between is deleted, and
  a title, tag, category or note that someone changes in between is overwritten.

## Answers that mislead

### Ignored filters

- The `insight` commands ignore an unknown ID in `--tags`. If none is left, you get all tags. `ff3` refuses a wrong ID
  only in the [other filters](reference.md#ids-in-reports).
- `insight transfer-total`, `transfer-tag` and `transfer-no-tag` apply `--accounts` only to the account that receives
  the money.
- `recurrences list-transaction` and `link-types list-transaction` return all transactions if the recurrence or link
  type has none.
- `search transactions` ignores these operators, and `ff3` [warns](scripting.md#search-transactions) about them:
  - a misspelled one
  - one in front of a bracket: `tag:(a b)` searches for the words `a` and `b`
  - one without a value in front of another one: `tag_is: type:withdrawal` finds all withdrawals
  - `user_action`, which Firefly III knows but never applies
- An operator without a value at the end of the query is applied with an empty value. Some then match everything:
  `type:withdrawal description_contains:` finds all withdrawals. `ff3` does not warn about it.
- `search transactions` also returns transactions that have an external URL for `no_external_url:true`,
  `any_external_url:false` and `-any_external_url:true`. The [scripting guide](scripting.md#search-transactions) shows
  how to find those without one.
- Firefly III does not report a value that an operator cannot use, and `ff3` does not check it: `amount_more:abc` finds
  every transaction, and `tag_is_not:"typo"` excludes nothing if there is no such tag.
- Operators for yes or no, such as `has_any_tag` and `reconciled`, take every value but `false` in lower case for true.
  `has_any_tag:no` and `reconciled:False` find the opposite of what they say.
- `%` and `_` are wildcards for any text and any character in words and in most operators that search for a part of a
  text, such as `description_contains`. The query `%` finds every transaction.
- A single dash excludes the word behind it: `RAILWAY - TICKET` finds what contains "RAILWAY" and not "TICKET".
- `search count-transactions --description` only counts descriptions that match exactly.
- These commands do not report a `--start` later than `--end`. Some return nothing, others swap the two dates:
  - `currencies list-budget-limit`
  - `budgets list`, `budgets get`, `budgets list-limit`, `budgets list-transaction-without-budget`, `categories get`
  - `list-transaction` of `budgets`, `categories`, `currencies`, `link-types`, `recurrences` and `tags`
- `budgets list`, `budgets get` and `categories get` show what was spent only with both `--start` and `--end`.

### Missing splits

Lists and searches can return a split transaction without all of its splits. `transactions get` returns all of them. Use
it before an [update](scripting.md#split-transactions), which deletes the splits you leave out.

### Lists that change

`--all` reads one page after the other. It fails if the number of entries changes in the meantime, or if entries move
from one page to another. Any edit can move them: preferences, attachments, transaction links, exchange rates, webhooks,
rules and some other lists have no fixed order in the database of Firefly III. So `ff3` can report that the list changed
although nothing was added or deleted.

It cannot notice everything. In these cases an entry can be missing without an error:

- Changes that cancel each other out, for example one entry is deleted and another one is added between two pages.
- A search that [counts a split several times](reference.md#whole-lists), if an entry moves to another page in the
  meantime.
- A change that is undone at once.
- A page of transactions that is too short, but not empty. Firefly III counts splits, so the number of transactions does
  not show that some are missing.

### Fields without effect

`ff3` refuses the fields and flags that Firefly III is known to
[always ignore](firefly-iii-api.md#fields-without-effect).
To make a currency primary, use `currencies set-primary` or the field `default`. To change the currency of a piggy bank,
use `transaction_currency_id`.

An object from `get` can hold such fields, and `ff3` then reports `unknown fields`. Remove them before an update, as
in [this recipe](scripting.md#change-a-list-inside-an-entry); `--print-fields` prints the accepted ones.

`accounts update` cannot remove the location of an account: with `null` in `latitude`, `longitude` and `zoom_level` it
reports success, but the location stays.

If you send an account with both `object_group_id` and `object_group_title`, the ID wins. To change the group by its
title, leave out the ID. To take an account out of its group, send only `"object_group_title": ""`. For a piggy bank,
this is the only way: `"object_group_id": "0"` in `piggy-banks update` changes nothing.

The location of a split needs `latitude`, `longitude` and `zoom_level`. If one is missing, `transactions store` reports
success but stores no location, and `transactions update` ends with a server error. To remove the location,
send `null` in all three.

### Misleading checks

- `rules validate-action-expression` answers `{"valid":true}` to invalid expressions too.
- A webhook ID that does not exist and a wrong token of `cron get` give `unauthorized: Unauthenticated.`, the same
  answer as a wrong access token. Without `--batch`, the message therefore names both.

### Unexpected values

- `transactions store` turns a time with an offset into the time zone of the server, so the day can change:
  `2026-01-31T23:30:00-05:00` is stored as `2026-02-01T04:30:00+00:00` if the server runs in UTC.
- With MariaDB and MySQL, names that differ only in case or accents are the same. If there is a tag `Fööd`, a
  transaction gets it instead of a new tag `Food`. `tools edit-transactions` refuses a name in another case, but
  notices accents only after the first change, and stops then.
- A new bill or webhook is inactive unless you send `"active": true`.
- `budgets store-limit` wants `currency_id` as a number, but `budgets get-limit` returns it as text. Send
  `currency_code` instead.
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
| `currencies list-exchange-rates` | Always. Use `exchange-rates list` instead |
| `currencies list-available-budget` | The currency has an available budget |
| `currencies list-recurrence`, `currencies list-rule` | Any recurrence or any rule exists |
| `data export-piggies` | A piggy bank exists |
| `budgets get-limit` | The limit belongs to another budget |
| `rules store`, `rules update` | An action such as `clear_category` has no `value`. Send `"value": ""` |
| `rules update` | A trigger such as `has_no_category` has no `value`. Send `"value": "true"` |
| `webhooks get-single-message` | The message belongs to another webhook |
| `search transactions` | The query has `created_on:` or `updated_on:`, also with a `-` in front. Use `created_at_on:` or `updated_at_on:` |
| `search transactions` | The query has `-sepa_ct_is:` or `-user_action:` |

Firefly III refuses attachments to a recurrence.

`ff3` refuses some fields that Firefly III would accept, such as a new `order` for an existing bill. The full
list is in [Fields the CLI cannot set](firefly-iii-api.md#fields-the-cli-cannot-set).

## One token for each address

The [keychain](reference.md#keychain) has one token for each address of Firefly III. Two config files for two users of
the same address would share it, and a command would act for the wrong user. `ff3 init` therefore asks before it
replaces another token. Answer no, and it offers to save the token in the config file.

If you reach the same Firefly III under two addresses, for example one at home and one outside, run `ff3 init` once for
each. Create another token for the second address, because Firefly III shows a token only once. The config file
then has the address of the last run. For the other one, use `--url` or `FIREFLY_URL`.
