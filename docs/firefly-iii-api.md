# Differences between Firefly III and its API description

For maintainers. The commands of `ff3` are generated from the API description of Firefly III, the "spec". In some places
the server does something else. This page lists these differences with their evidence, so that you can check after an
[upgrade](maintenance.md#upgrading-the-firefly-iii-version) which of them still exist.

Everything here compares spec 6.7.8 (`api/firefly-iii/v1.yaml`) with server 6.7.23 on PostgreSQL. The column "Checked"
says how:

- "server": a request was sent and the answer or the stored object was looked at.
- "source": read in the PHP code of the server only.

Contents:

- [Rules for the overlay](#rules-for-the-overlay)
- Corrected in the overlay: [Added operations](#added-operations), [Query parameters](#query-parameters),
  [Body fields](#body-fields), [Answers](#answers)
- Left as they are: [Required fields](#required-fields), [Ignored query parameters](#ignored-query-parameters),
  [Fields the CLI cannot set](#fields-the-cli-cannot-set), [Fields the server ignores](#fields-the-server-ignores),
  [What an update keeps](#what-an-update-keeps)
- [Server behaviour](#server-behaviour)
- [How spec and server are compared](#how-spec-and-server-are-compared)
- [Handling a new difference](#handling-a-new-difference)

## Rules for the overlay

`api/firefly-iii/overlay.yaml` holds the corrections. An action belongs there only if a command would otherwise not
work, lose data, or do something else than it says. Style and lint findings in the spec are no reason.

oapi-codegen applies the actions in the order of the file:

- `update` merges into the node that the target selects. Mappings are merged key by key, lists get the new items at the
  end, single values are replaced. It never removes anything.
- `remove` deletes the node.
- To replace a node, for example the schema of a parameter, remove it first and then update its parent.
- To rename a parameter, update its `name`; select it by the old name.
- With `strict: true`, `make generate` fails if a target selects nothing.

Three tests read the overlay too. `spec-routes` and `TestCompleteness` have to see which operations it adds, and
`WireSuite` applies it to the spec. `spec-routes` therefore fails on a target that breaks one of these rules:

| Target | Allowed |
| --- | --- |
| `$.paths` | Only `update` with complete path entries. This is the only way to add an operation |
| `$.paths['<path>']` and `$.paths['<path>'].get` (or another method) | Nothing |
| Below an operation, such as `$.paths['<path>'].get.parameters` | `update` and `remove`, filters included |
| `$.components` and below | `update` and `remove` |
| Anything else, such as `$`, `$..x`, `$.info`, or a wildcard or filter for path or method | Nothing |

Do not select by index (`parameters[3]`). After an upgrade, the index would hit another parameter without an error.
`WireSuite` fails on such a target. It knows only `.key`, `['key']`, `[?@.key=='value']` and `[?@=='value']`; another
form needs a case in `cmd/internal/compose/spec_integration_test.go`.

Strict mode only shows that a target selects something, not that it is the right node. So every action needs a case in
`internal/adapter/firefly/client/overlay_test.go`, or in `operations_test.go` for an answer.

## Added operations

The server has 248 routes under `/api/v1`. The spec describes 244 of them. The overlay adds the others:

| Route (`GET`) | Operation ID | Command | Evidence |
| --- | --- | --- | --- |
| `/v1/insight/expense/subscription` | `insightExpenseSubscription` | `insight expense-subscription` | Same server action as `expense/bill` |
| `/v1/insight/expense/no-subscription` | `insightExpenseNoSubscription` | `insight expense-no-subscription` | Same server action as `expense/no-bill` |
| `/v1/notifications/test/{channel}` | `testNotification` | `notifications test` | Answers 204 without content for `email` |
| `/v1/preferences-list/{preferenceList}` | `getPreferenceList` | `preferences-list get` | Takes several names, separated by commas |

The IDs and descriptions are our own. If a later spec contains one of these routes, its ID will probably differ, and
with it the name of the command.

## Query parameters

The server ignores a parameter that it does not know. A wrong name in the spec therefore gives a command that reports
success and returns unfiltered data.

| Command | Spec | Server | Evidence | Checked |
| --- | --- | --- | --- | --- |
| `summary get-basic` | `currency_code` | `code` | `code=NOPE` gives 422; `currency_code=NOPE` gives 200, unfiltered | server |
| `accounts list-transaction` | `type` | `types` | `type=deposit` is ignored, `types=withdrawal` filters, `types=bogus` gives 422 | server |
| `bills list-transaction`, `subscriptions list-transaction` | `type` | `types` | On a bill with withdrawals only, `types=deposit` returns nothing and `types=bogus` gives 422; `type` is ignored | server |
| `chart get-account-overview`, `chart get-balance` | `preselected` allows `empty` | Refuses it | 422 `The selected preselected is invalid.` | server |
| `chart get-account-overview` | No filter by account | `accounts[]` | With `accounts[]=<id>`, only this account is returned | server |
| `data destroy` | `unused` is a list | A boolean | `unused=true` gives 204, `unused=1` gives 422 `The selected unused is invalid.` | server |
| `batch finish` | No parameter | `apply_rules` | `apply_rules=true` in the query runs the rules. In the body it does nothing, because the server compares with the text `true` | server |

These lists have pages, but the spec lacks `limit` and `page`. With three objects, `limit=1&page=2` gave
`per_page` 1, `current_page` 2 and `total_pages` 3:

- `budget-limits list`
- `budgets list-limit`
- `bills list-rule`
- `subscriptions list-rule`
- `webhooks get-messages` (there were no messages; the answer repeated `per_page` 1 and `current_page` 2)

The server reads lists in two forms, and drops values without an error if it gets the other one. An action that adds a
list needs the right `explode`:

| Parameter | Form | The other form |
| --- | --- | --- |
| `accounts[]` and the others with `[]` | `accounts[]=1&accounts[]=5` (`explode: true`) | `accounts[]=1,5` filters by 1 only. Without `[]`, the filter is ignored |
| `types` of `autocomplete get-accounts` | `types=asset,expense` (`explode: false`) | `types=asset&types=expense` filters by `expense` only |

## Body fields

`ff3` refuses body fields that the spec lacks, so a missing field makes a function of the server unreachable.

| Schema | Correction | Evidence | Checked |
| --- | --- | --- | --- |
| `BudgetLimitStore` | `currency_id` is an integer | `"1"` gives 500, `1` gives 200 | server |
| `PiggyBankAccountStore` | `account_id` | The server requires `accounts.0.account_id` | server |
| `PiggyBankStore` | `transaction_currency_id`, `transaction_currency_code` | Without one of them 422 | server |
| `AccountUpdate` | `liability_direction` | `debit` on a loan with `credit`: 200, changed | server |
| `TransactionStore` | `batch_submission` | `true` stores a journal that is not completed. Only such journals are processed by `batch finish` | server |
| `TransactionUpdate` | `batch_submission` | None: the update request reads it, but nothing uses it. After an update with `true`, `batch finish` with `apply_rules=true` did not run the rules | server |
| `RuleTriggerUpdate` | `prohibited` | `true` negates the trigger. Without the field, reading a rule and sending it back turned `true` into `false` | server |
| `AttachableType` | `Category`, `Transaction`, `Recurrence` | Listed in `valid_attachment_models` of the server; the first two give 200 | server |

About single rows:

- `BudgetLimitStore` is the only schema with a numeric currency ID. All other bodies with a currency ID accept
  it as text, as the server returns it.
- `prohibited` is copied unchanged from `RuleTriggerStore` of the spec.
- `Transaction` as `attachable_type` needs the ID of an internal database row that the API never shows. The server
  then attaches the file to the split. The usable way is `TransactionJournal` with the `transaction_journal_id`.
- `Recurrence` is in the list of the server, but `IsValidAttachmentModel` has no case for it. Every ID is refused with
  422 `The given ID seems invalid for this model.`

## Answers

`currencies set-primary` (`POST /v1/currencies/{code}/primary`): the spec says 204, the server answers 200 with the
currency. The overlay replaces the answer. The command would work without it, but its help would announce no output.

## Required fields

Several schemas require fields that they do not define. `ff3` does not check required fields, so these mistakes do no
harm and stay as they are:

| Schema | Requires, but does not define | Server |
| --- | --- | --- |
| `AccountUpdate` | `type` | 200 without it. With it, the server also requires `account_role` |
| `CurrencyExchangeRateStore` | `rates` | Wants the defined `rate`; `rates` alone gives 422 |
| `CurrencyExchangeRateStoreByDate` | `date` | 200 without it; the date is in the path |
| `PiggyBankStore` | `account_id` | Wants `account_id` in the items of `accounts`, see [Body fields](#body-fields) |
| `PiggyBankAccountUpdate` | `id` | Wants the defined `account_id`; `id` alone gives 422 |
| `WebhookStore` | `trigger`, `response`, `delivery` | Wants the defined plurals; the singular fields give 422 |

The reverse exists too. These updates need fields that the spec does not require:

| Command | Needs | Without it |
| --- | --- | --- |
| `recurrences update` | `transactions` | 422 `Need at least one transaction.` |
| `webhooks update` | `triggers`, `responses`, `deliveries` | 422 |
| `transactions update`, several splits | `group_title` | Refused |

## Ignored query parameters

The spec has these parameters, and the server does not use them. `knownIgnored` in `test/e2e/drift_test.go` lists the
same flags; the test fails if the server starts to read one.

| Command | Flags | Reason |
| --- | --- | --- |
| `exchange-rates get`, `exchange-rates get-on-date`, `tags get` | `--limit`, `--page` | The answer is a single object |
| `search accounts` | `--limit`, `--page` | Ignored |
| `rule-groups test` | `--limit` | All results are on one page, `per_page` is 31337 |
| `rule-groups test` | `--search-limit`, `--triggered-limit` | Not read (source) |

`rules test` also puts everything on one page. The spec has no `limit` for it, so there is nothing to correct.

## Fields the CLI cannot set

The server reads these fields, the spec lacks them, and `ff3` refuses them. An update does not lose them. Add an
overlay action if a user needs one, with a test that the server applies the value.

| Command | Field | Checked |
| --- | --- | --- |
| `accounts store`, `accounts update` | `object_group_id`, `object_group_title` | server |
| `accounts update` | `type` | server |
| `transactions store`, `transactions update` | `latitude`, `longitude`, `zoom_level` | server |
| `attachments update` | `attachable_id`, `attachable_type` | server |
| `bills update` | `order` | server |
| `bills store`, `subscriptions store`, `subscriptions update` | `order` | source |
| `recurrences store`, `recurrences update` | Names instead of IDs, such as `source_name` and `category_name` | source |

## Fields the server ignores

`ff3` accepts these fields because the spec has them. The server reports success and changes nothing.

| Command | Field | Checked |
| --- | --- | --- |
| `currencies store`, `currencies update` | `primary` | server |
| `link-types store` | `editable`; `false` is stored as `true` | server |
| `piggy-banks update` | `currency_id`, `currency_code` | server |
| `piggy-banks store` | `active`, `id` | server |
| `budgets store-limit`, `budgets update-limit` | `period`; stays empty | server |
| `webhooks update` | `secret` | server |

## What an update keeps

`get` returns fields that `update` does not accept. For each of them it was checked whether the stored value survives

- an update that changes another field only, and
- an update with the whole object from `get`, filtered with `--print-fields` as in the
  [scripting guide](scripting.md#change-a-list-inside-an-entry).

All fields in this table keep their value in both cases:

| Command | Fields that `update` does not accept |
| --- | --- |
| `accounts update` | `object_group_id`, `object_group_title`, `object_group_order`, `type` |
| `attachments update` | `attachable_id`, `attachable_type` |
| `bills update`, `subscriptions update` | `order`, `object_group_order` |
| `budgets update` | `currency_id`, `currency_code` |
| `recurrences update` | `type`, `repetitions[].id`; per transaction the names, `subscription_id`, `foreign_currency_code` |
| `rules update` | `rule_group_title` |
| `transactions update` | `latitude`, `longitude`, `zoom_level`, `import_hash_v2`, `recurrence_id`, `recurrence_count`, `recurrence_total` |

Not checked, because no test could create a value:

- the object group of a budget;
- `original_source` of a transaction, which the server stored as `null` even when it was sent;
- `members` of a user group.

The other fields that `update` lacks are calculated by the server, such as balances and timestamps, or are IDs of rule
triggers and actions, which every update replaces.

## Server behaviour

These facts are not corrected by the overlay. The end-to-end tests rely on some of them, so a test that fails
after an upgrade may only show that Firefly III has changed. [Known limits](known-limits.md) and the
[scripting guide](scripting.md) describe what they mean for users.

### Server errors

| Command | Answer | Cause |
| --- | --- | --- |
| `currencies list-exchange-rates` | 500 `Method ...ListController::cer does not exist.` | The route names a method that does not exist. The same on SQLite |
| `currencies list-available-budget` | 500, once the currency has an available budget | Reads an array offset on null |
| `currencies list-recurrence`, `currencies list-rule` | 500, once any recurrence or any rule exists | An error in a call of `array_any()` |
| `data export-piggies` | 500 `[b] Piggy bank repetitions are EOL.`, once a piggy bank exists | The export reads the account of a piggy bank, which can have several |
| `budgets get-limit` | 500 `20028: The budget limit does not belong to the budget.` | The limit of another budget gives 500, not 404 |
| `webhooks get-single-message` | 500 `200040: Webhook and webhook message are no match` | The message of another webhook gives 500, not 404 |
| `rules store`, `rules update` | 500 `Undefined array key "value"` | An action without `value`; `""` and `null` are accepted. In `rules update` also a trigger without `value` |

### Webhooks

- An unknown ID gives 401 `Unauthenticated.` instead of 404, for every command with a webhook ID. The body is the same
  as for a wrong token, so `ff3` cannot tell them apart and shows the hint about the token.
- Webhooks are sent at once, right after the answer to the request that triggers them.
- `active` is `false` if it is not sent. URLs with `http://` are accepted.

### Users and tags

- `users update` keeps the current role if the body has any valid `role`, whatever its value. Without `role`, the role
  is removed, and a later update does not bring it back. Without `blocked`, it becomes `false`.
- `ff3` sends such an update without a warning, because it is a valid request.
- `tags get`, `tags update` and `tags delete` look for the name first and then for the ID. A tag with `/` in its name
  can only be reached by its ID.

### Transactions

- `transactions update` deletes the splits that are missing in a body in which others have their
  `transaction_journal_id`. Without any such ID, it changes nothing in a transaction with several splits and answers
  200.
- `transactions get` returns the splits in another order than they were stored.
- An ID wins over a name: with an old `category_id`, a new `category_name` is ignored. The same holds for accounts,
  budgets and bills.

### Rules

- `rules update` replaces the whole list of triggers or actions.
- A trigger with the `value` `""` or `null` is refused with 422. A trigger stored without `value` comes back with
  `"value": "true"`.
- On `store`, the triggers are numbered in the order of the list, and a given `order` is ignored. The first update can
  change the numbers, even if it only changes the title, but not the sequence.
- A rule without triggers is refused with a message on the field `title`.
- `rules validate-action-expression` answered `{"valid":true}` to every expression that was tried, invalid ones
  included.
- Deleting a rule group deletes its rules.

### Other bodies

- `virtual_balance: "0"` in an account is refused with 422, as are empty strings in several fields, such as the
  `description` of a recurrence.
- `null` is refused with 422 in several fields that the spec marks as nullable, for example `auto_budget_type` of a
  budget, `end_date` of a bill and `object_group_id` of a piggy bank.
- A bill without `active` is stored as inactive. The server changes an `order` of 0 to the next number.
- The dates of a budget limit must be before 2038-01-17.
- `name`, `inward` and `outward` of a link type must each be unique. Deleting a link type keeps its links.
- `recurrences store` ignores `destination_name`, which the spec lacks. The destination is a `destination_id`.
- `piggy-banks store` answers with the type `piggy_banks`, `get` and `list` with `piggy-banks`.

### Queries

- `insight` commands ignore unknown IDs in their filters. If no ID is left, they return the sums of everything.
  `chart get-balance` answers 422 for unknown IDs.
- `--accounts` of `insight transfer-total`, `transfer-tag` and `transfer-no-tag` matches only the destination account.
  For `transfer-asset`, `transfer-category` and `transfer-no-category` it matches both sides.
- `chart get-account-overview` without `--preselected` and `--accounts` uses the preference `frontpageAccounts`, and
  creates it if it does not exist.
- `summary get-basic` returns `monetary_value` as text. The spec says number.
- An `end` before `start` is refused by `insight`, `chart` and `summary` with an untranslated text, such as
  `validation.after_or_equal`. `transactions list` accepts it.
- `data export-transactions` refuses a single day and ignores unknown IDs in `--accounts`. The CSV files have a `'` in
  front of negative amounts, and some rows are shorter than the header or shifted.
- `data destroy --unused` affects accounts only. `data destroy --objects rules` also deletes the rule groups.
- `recurrences list-transaction` and `link-types list-transaction` do not filter by the ID. Dates and types are applied.
- `autocomplete get-transaction-types` ignores `limit` without a `query`. `search count-transactions` compares
  `description` exactly.
- `cron get` accepts `force=true` and refuses `force=1`.
- `release-notes get` answers 200 with empty notes for an unknown version.

### Database

On SQLite, the server stores the date of an exchange rate with a time and looks it up without. `get-on-date`,
`update-on-date` and `delete-on-date` of `exchange-rates` then fail with 404 or 500. The end-to-end tests therefore use
PostgreSQL, where all three work.

## How spec and server are compared

Two end-to-end tests in `test/e2e/drift_test.go` compare them on every run.

`spec-routes` compares all routes. `test/e2e/firefly/routes.php` runs in the container of the server and prints the
routes of Laravel, without creating a controller. The test compares them with the paths of `v1.yaml` and those that the
overlay adds. Names of path parameters do not matter.

`spec-params` compares the query parameters. `test/e2e/firefly/params.php` reads the source of each server action and of
its request classes and collects the names that they read. The test then looks for every flag of `commands.golden` among
them. It has these limits:

- It reads source text, so it misses a parameter that is read in an unusual way. The test then fails although the server
  uses the flag. Correct the script or add the flag to `knownIgnored`, with the reason.
- It does not report parameters that the server reads and the spec lacks. The script also collects names of
  other arrays, which would give hundreds of wrong findings.
- `currencies list-exchange-rates` is left out, because its route has no server method.

No test compares request bodies. The tables above come from a comparison by hand, in the same way as `params.php`: the
validation rules and the names that the request classes read, against the fields of the body types. It gives false
findings in both directions, so send a request before you act on one.

The end-to-end tests of the added operations are the only check that our own descriptions match the server.

## Handling a new difference

- A route that only the server has becomes a command through an overlay action that adds its operation.
- A spec operation that the server no longer has goes into `notServed` in `test/e2e/drift_test.go`, with a comment that
  names the reason and the server version. Its end-to-end test then expects `not found` or `unexpected response`.
- A parameter that the server reads under another name is renamed in the overlay. One that the server ignores goes
  into `knownIgnored`.
- For a body field, look at the user: if data is lost or a command does not work without it, add an action. Otherwise
  add it to the tables on this page.
- Write the evidence into this page: what was sent and what the server answered.
