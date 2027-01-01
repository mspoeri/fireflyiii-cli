# Firefly III API

The commands of `ff3` are generated from the API description of Firefly III, the "spec". This page explains how to take
over a new version of it, and where the server does something else than the spec says.

## Keeping the CLI in sync with the API

Three files in `api/firefly-iii` and one test file decide which commands exist:

| File | Content |
| --- | --- |
| `v1.yaml` | The spec, an unchanged copy from [firefly-iii/api-docs](https://github.com/firefly-iii/api-docs) |
| `client.yaml` | The comment at the top names the file and the commit that `v1.yaml` was copied from |
| `overlay.yaml` | Corrections, applied when the code is generated: what the server does and the spec lacks or gets wrong |
| `cmd/internal/compose/testdata/commands.golden` | The result: every command with its flags and route |

Never edit `v1.yaml`, not even for a linter or an obvious mistake. Otherwise a comparison with upstream shows your
changes too.

### Checking for a new version

Spec and server are released separately, and their versions often differ. This prints the last commit that changed the
published specs, the newest spec and the newest server:

```bash
api=https://api.github.com/repos/firefly-iii
curl -fsSL "$api/api-docs/commits?path=dist&per_page=1" | jq -r '.[0].sha'
curl -fsSL "$api/api-docs/contents/dist" | jq -r '.[].name' | grep '^firefly-iii-v.*-v1.yaml$' | sort -V | tail -1
curl -fsSL "$api/firefly-iii/releases/latest" | jq -r .tag_name
```

Compare the first two with the comment in `client.yaml` and the third with `E2E_FIREFLY_IMAGE` in the `Makefile`. If
only the server is new, start at step 3 below.

### Upgrading to a new version

The [nightly contract tests](development.md#newest-firefly-iii-every-night) show whether the newest server already breaks
something, before you upgrade.

1. Look at the changes. Upstream puts the current date into the examples of every file, so this hides the dates:

   ```bash
   new=https://raw.githubusercontent.com/firefly-iii/api-docs/<commit>/dist/<file>
   norm() { sed -E 's/20[0-9]{2}-[0-9]{2}-[0-9]{2}( @ [0-9:]+)?/DATE/g'; }
   diff <(norm < api/firefly-iii/v1.yaml) <(curl -fsSL "$new" | norm)
   ```

2. Take over the spec with `curl -fsSL -o api/firefly-iii/v1.yaml "$new"`. Write its file name and commit into the
   comment of `client.yaml` and into `internal/licenses/NOTICE`, and its number of operations
   (`grep -c operationId: api/firefly-iii/v1.yaml`) into `specOperations` in `test/e2e/firefly_test.go`.
3. If there is a new server, set `E2E_FIREFLY_IMAGE` in the `Makefile` to it, with its digest.
4. Generate the code and the list of commands:

   ```bash
   make generate
   go test -tags unit -run TestFireflyCommandsSuite ./cmd/internal/compose/ -update
   ```

5. Read the diff of `commands.golden`, see
   [New, renamed and removed operations](#new-renamed-and-removed-operations).
6. [Check every overlay action](#checking-the-overlay) by hand. A new field that holds a date but has no format `date`
   or `date-time` needs an [overlay entry](#evidence-for-the-overlay), or `ff3` does not check it. In the path and the
   query, `ff3` takes both formats as a day `YYYY-MM-DD`: a new parameter with the format `date-time` would be refused
   with a time.
7. If the new spec requires more fields in the body of a `POST`, check that the server needs them, see
   [Required fields](#required-fields).
8. If `TestPathArgs` fails, the new spec has another path with arguments. Look up in the server what each one is:
   `routes/api.php` has the route, and `config/bindables.php` the class whose `routeBinder` reads the value. Add the
   path to `pathArgs`, and the name of an ID to `isPathID` in `internal/adapter/firefly/id.go`. Only a value that the
   server converts with `(int)` and nothing else is an ID.
   If `TestBodyNames` or `TestQueryNames` fails, there is a new field that looks like an ID, or a new flag, see
   [IDs](#ids).
9. Run the checks for Go changes of [AGENTS.md](../AGENTS.md). [Which check reports what](#which-check-reports-what)
   helps with a failure. The contract tests expect most known errors of the server, so a fixed one shows up as a
   failed test. If `search-operators` fails, add or remove the names that it reports in `searchOperators` or
   `yesOrNoOperators` in `internal/adapter/firefly/search.go`, and correct the number of all operators in
   `TestKnownOperators` next to it. Add a new operator for an amount to `amountOperators` too, which no test compares.
   `operatorsWithoutEffect` in the same file lists the operators that the server knows but never applies. The `search`
   tests fail if it starts to apply one. To find new ones, look in `updateCollector` of `OperatorQuerySearch.php` for a
   branch that does nothing. `failingTerm` next to it refuses the operators for which `updateCollector` has no
   branch, some of them only if they are negated. To find new ones, search for every operator with and without a dash in
   front: the answer is a 500 with `Unsupported search operator`.
   `uncheckedActions` in `content.go` has the rule actions that fail without a `value`. No test finds a new one: if the
   spec has a new type of action, send it without a `value`.
10. Compare the rules in `report.go`, `text.go` and `transactions.go` of the adapter with the sources that their comments
    name. `reportAccounts` in `report.go` has the types of accounts that each report accepts. A new `insight` command
    gets asset accounts and liabilities, and `TestReportIDs` fails until you have looked up whether that is right. If
    `TestUsage` fails, the spec has a new wording for ignored accounts: add it to `paramUsage` in the same file and to
    `refusedAccounts` in `cmd/internal/compose/help_integration_test.go`.
    `notUpdatable` in `transactions.go` prevents that an update moves money. If the server starts to give the same account
    to the splits of further transaction types, `tools edit-transactions` stops only after the first such transaction,
    and no test finds it before.
    `lossCheckOf` in `loss.go` has the updates that delete what they leave out. No test finds a new one: for a new field
    in the body of an update, check that an update without it keeps the value.
11. Update the versions and the facts in the comments of `overlay.yaml` and, in the adapter, of `binding.go`,
    `content.go`, `lookup.go`, `loss.go`, `meta.go`, `search.go`, `text.go` and `transactions.go`, in
    [Known limits](known-limits.md), in [Search transactions](scripting.md#search-transactions) and on this page.

### New, renamed and removed operations

| Upstream | Effect | What to do |
| --- | --- | --- |
| Adds an operation | It becomes a command without any Go code | Check the name in the diff. If it collides or misleads, set the verb in `FireflyVerbOverrides` (`internal/handler/firefly_names.go`) and in its test `TestOverrides`. If it is a GET request that makes the server act, mark it as changing, see `Changes` in [Layers](architecture.md#business-logic), and add it to `actingReads` in `cmd/internal/compose/help_integration_test.go`. If one call can delete everything of a kind or of a user, add it to `confirmedOperations` next to `FireflyVerbOverrides`, and to `bulkDeletions` in the same test file. Add a contract test |
| Adds an operation that the server does not have yet | The command only gives errors, and `spec-routes` and `spec-params` report it | Add the route to `notServed` in `test/e2e/drift_test.go`, with the reason and the server version. Add the command to `neverAnswered` in `test/e2e/every-command_test.go`, because it can never succeed. Add a contract test that expects the error, and a line in [Known limits](known-limits.md) |
| Adds a parameter `page` | If `data` in the answer is an array, the command gets `--all`. Otherwise `TestAllFlag` fails | Check on a server what the command returns. If it is a single entry, remove `page` and `limit` in `overlay.yaml`, as for `/v1/tags/{tag}`. If it is a list, correct the answer there |
| Renames an operation ID | The verb changes | To keep the old verb, add the new ID to `FireflyVerbOverrides` |
| Changes a path or a parameter name | The group or a flag changes | The old name cannot be kept |
| Removes an operation that the server still has | The command disappears, and `spec-routes` reports the route | Add the operation to `overlay.yaml` |
| Keeps an operation that the server no longer has | The same as for an operation that it does not have yet | The same |

The server can lack an operation because spec and server are released separately. Do not wait for it, and leave
`E2E_FIREFLY_IMAGE` as it is. Once a new server has the route, `spec-routes` reports the entry in `notServed`. Remove it
then, with the entry in `neverAnswered` and the line in Known limits, and let the test expect success.

A command or flag that changes or disappears breaks the scripts of users. Mark the commit as a breaking change, so that
the [version](releases.md#version) shows it.

No operation can be left out: a unit test fails if `exclude-operation-ids` in `operations.yaml` contains one.

### Checking the overlay

If upstream fixes something that the overlay fixes too, no check reports it: both are merged, and all tests pass. The
overlay then hides later changes of upstream. This lists the actions:

```bash
grep -A1 -- '- target:' api/firefly-iii/overlay.yaml
```

1. Look up each target in the new `v1.yaml`. If upstream now has what the action adds or changes, remove the action, its
   case in `TestOverlay`, its row under [Evidence for the overlay](#evidence-for-the-overlay), and what the comments of
   the tests say about it. The generated files should change only in comments, or in the name of a type if upstream
   writes the same thing in another way. A command or flag that changes in `commands.golden` is a real difference.
2. Otherwise, check with the [evidence](#evidence-for-the-overlay) that the server still needs it: send the request
   again.

An operation that the overlay adds probably gets another ID when upstream adds it, and with it another command name.

### Which check reports what

| Check | Reports |
| --- | --- |
| `make generate` | An overlay action whose target is gone from the spec; a route that both the spec and the overlay add |
| `TestGolden` (unit) | Commands, flags or routes that were added, removed or renamed |
| `TestCompleteness` (unit) | An operation of the spec or the overlay without a command |
| `TestAllFlag` (unit) | An operation with `page` that answers with a single entry |
| `TestBatchExamples` (unit) | An example line in the help that its own command refuses, that lacks a part or that is too long |
| `TestOverlay` (unit) | An overlay action without its effect in the generated client |
| `TestBodyNames`, `TestQueryNames` (unit) | A body field that looks like an ID, or a query parameter, that is new or gone, see [IDs](#ids) |
| `TestPathArgs` (unit) | A path with arguments that is new or gone |
| `TestTable` (unit) | A required body field of the overlay that did not reach the table of operations |
| `TestSometimesRequired` (unit) | An entry of `sometimesRequired` without effect, see [Required fields](#required-fields) |
| `TestStoreRequired` (unit) | A field that the spec newly requires, or no longer requires, in one of the commands it lists, see [Required fields](#required-fields) |
| `WireSuite` (integration) | A request, a help text, an output of `--print-fields`, or an error for a missing flag or a value outside an enum that does not match the spec with the overlay; an overlay target of a form it does not know |
| `TestReportIDs` (integration) | A new or removed `insight` command, see step 10 of [Upgrading](#upgrading-to-a-new-version) |
| `spec-routes` (contract) | Routes that the server has and the spec with the overlay lacks, and the reverse |
| `spec-params` (contract) | Flags that the server does not read. It does not report parameters that the spec lacks |
| `search-operators` (contract) | Search operators that the server has and `ff3` does not know, and the reverse; the same for those that take only `true` or `false` |
| `no-effect` (contract) | A removed field or flag that the server now reads. Remove its overlay action then |
| `refused` (contract) | An input that `ff3` refuses and that the server no longer misreads. The comment of the test names the check in `ff3`. Look whether it is still needed |
| `TestContract` itself (contract) | A command generated from the API description, so none of `tools`, that the server has not answered as expected in any contract test, and an entry of `neverAnswered` whose command now works or no longer exists |
| The test of each group (contract) | Different behaviour: answers, field names, error messages |

After `make build`, the three comparisons with the server run on their own. For one group, add its name, for example
`|accounts`, to the expression:

```bash
export E2E_CLI_BINARY="$PWD/build/bin/ff3"
export E2E_FIREFLY_IMAGE=... E2E_POSTGRES_IMAGE=...   # the values in the Makefile
go test -tags e2e -count=1 -run '^TestContract$/^(spec-routes|spec-params|search-operators)$' ./test/e2e/
```

## Rules for the overlay

An action belongs in `overlay.yaml` only if a command would otherwise not work, lose data, or do something else than
it says. That includes fields and parameters that the server ignores: the overlay removes them, so that `ff3` refuses
them. Style and lint findings in the spec are no reason. Every action needs

- a test for its effect in `internal/adapter/firefly/client/overlay_test.go`, or in `operations_test.go` for an
  answer, a required body field or a summary.
  `make generate` only fails if a target selects nothing, not if it selects the wrong node;
- its [evidence](#evidence-for-the-overlay) on this page: what was sent and what the server answered.

For example, the server reads `code`, but the spec calls the parameter `currency_code`:

```yaml
- target: $.paths['/v1/summary/basic'].get.parameters[?@.name=='currency_code']
  description: The server reads code, not currency_code.
  update:
    name: code
```

oapi-codegen applies the actions in the order of the file:

- `update` merges into the node that the target selects. Mappings are merged key by key, lists get the new items at the
  end, single values are replaced. It never removes anything.
- `remove` deletes the node. To replace a node, for example the schema of a parameter, remove it first and then update
  its parent.
- To rename a parameter, select it by the old name and update its `name`.

After a change, run `make generate` and the `-update` run of
[Upgrading to a new version](#upgrading-to-a-new-version), and look whether the diff of the generated files shows the
correction and nothing else. `TestOverlay` then checks its effect, `WireSuite` the requests, and a contract test that
the server uses it.

`spec-routes` and `TestCompleteness` read the overlay to see which operations it adds, and `WireSuite` applies it to the
spec. They understand only these targets:

| Target | Allowed |
| --- | --- |
| `$.paths` | Only `update` with complete path entries. This is the only way to add an operation |
| Below an operation, such as `$.paths['<path>'].get.parameters` | `update` and `remove`, filters included |
| `$.components` and below | `update` and `remove` |
| Anything else, such as a path, an operation, `$..x`, or a wildcard or filter for path or method | Nothing |

Do not select by index (`parameters[3]`): after an upgrade, the index would hit another parameter without an error.
`WireSuite` knows only `.key`, `['key']`, `[?@.key=='value']` and `[?@=='value']`. Another form needs a case in
`cmd/internal/compose/spec_integration_test.go`.

## Evidence for the overlay

Everything from here on compares spec 6.7.8 with server 6.7.25 on PostgreSQL. A request was sent for each row, to
this server or to an older one with the same code, unless it says "source": then it was only read in the PHP code of the
server.

### Added operations

The server has these routes, and the spec does not. IDs and descriptions are our own.

| Route (`GET`) | Evidence |
| --- | --- |
| `/v1/chart/account/expense` | Withdrawals by destination account, with `entries.spent`. `start` and `end` are required and can be the same day. `accounts[]`, `preselected` and `period` are checked, but change nothing, so the overlay leaves them out |
| `/v1/chart/account/revenue` | The same for deposits by source account, with `entries.earned` |
| `/v1/insight/expense/subscription` | Same server action as `expense/bill` |
| `/v1/insight/expense/no-subscription` | Same server action as `expense/no-bill` |
| `/v1/notifications/test/{channel}` | Answers 204 without content for `email` |
| `/v1/preferences-list/{preferenceList}` | Takes several names, separated by commas |

### Query parameters

The server ignores a parameter that it does not know. A wrong name in the spec therefore gives a command that reports
success and returns unfiltered data.

| Command | Spec | Server | Evidence |
| --- | --- | --- | --- |
| `summary get-basic` | `currency_code` | `code` | `code=NOPE` gives 422; `currency_code=NOPE` gives 200, unfiltered |
| `accounts list-transaction` | `type` | `types` | `type=deposit` is ignored, `types=withdrawal` filters, `types=bogus` gives 422 |
| `bills list-transaction`, `subscriptions list-transaction` | `type` | `types` | On a bill with withdrawals only, `types=deposit` returns nothing and `types=bogus` gives 422; `type` is ignored |
| `chart get-account-overview`, `chart get-balance` | `preselected` allows `empty` | Refuses it | 422 `The selected preselected is invalid.` |
| `chart get-account-overview` | No filter by account | `accounts[]` | With `accounts[]=<id>`, only this account is returned |
| `data destroy` | `unused` is a list | A boolean | `unused=true` gives 204, `unused=1` gives 422 `The selected unused is invalid.` |
| `batch finish` | No parameter | `apply_rules` | `apply_rules=true` in the query runs the rules. In the body it does nothing, because the server compares with the text `true` |
| `budget-limits list`, `budgets list-limit`, `bills list-rule`, `subscriptions list-rule`, `webhooks get-messages` | No parameters for pages | `limit`, `page` | With three objects, `limit=1&page=2` gave `per_page` 1, `current_page` 2 and `total_pages` 3. There were no webhook messages; the answer repeated `limit` and `page` |

Some dates have no format `date` in the spec. `ff3` needs it to [check them](architecture.md#request-validation):

| Command | Value | Evidence |
| --- | --- | --- |
| `exchange-rates get-on-date`, `delete-on-date`, `update-on-date`, `store-by-date` | `<date>` | `delete-on-date EUR USD 2026-02-30` deleted the rate of 2026-03-02 |
| `recurrences store`, `recurrences update` | `repetitions[].moment`, a date only for the type `yearly` | `2027-02-30` repeated on March 2. `2027-13-01` gave a 500 but was saved, and then `recurrences list` gave a 500 too |
| `autocomplete get-accounts` | `--date` | 422 for `2026-02-30`; the format is added so that all dates are checked in the same way |

The server reads lists in two forms, and drops values without an error if it gets the other one. An action that adds a
list needs the right `explode`:

| Parameter | Form | The other form |
| --- | --- | --- |
| `accounts[]` and the others with `[]` | `accounts[]=1&accounts[]=5` (`explode: true`) | `accounts[]=1,5` filters by 1 only. Without `[]`, the filter is ignored |
| `types` of `autocomplete get-accounts` | `types=asset,expense` (`explode: false`) | `types=asset&types=expense` filters by `expense` only |

### Body fields

`ff3` refuses body fields that the spec lacks, so a missing field makes a function of the server unreachable.

| Schema | Correction | Evidence |
| --- | --- | --- |
| `BudgetLimitStore` | `currency_id` is an integer | `"1"` gives 500, `1` gives 200. All other bodies accept the ID as text |
| `CurrencyStore`, `CurrencyUpdate` | `default` instead of `primary` | `"primary": true`: 200, no change. `"default": true`: 200, the currency is primary. `"default": false`: 200, no change, so only `true` is allowed |
| `PiggyBankAccountStore` | `account_id` | The server requires `accounts.0.account_id` |
| `PiggyBankStore` | `transaction_currency_id` | Without a currency 422. The server also accepts `transaction_currency_code`, but stores the primary currency: with `USD` on an account in USD, the piggy bank was in EUR |
| `PiggyBankUpdate` | `transaction_currency_id` instead of `currency_id` and `currency_code` | `"transaction_currency_id": "12"`: 200, EUR became USD. `null` gives 500. With the fields of the spec, or with `transaction_currency_code`: 200, no change |
| `AccountUpdate` | `liability_direction` | `debit` on a loan with `credit`: 200, changed |
| `AccountStore`, `AccountUpdate` | `object_group_id`, `object_group_title` | 200, the account is in the group. With both, the ID wins, but in an update an empty or null title removes the account from its group, even with an ID. A `null` ID gives 422 |
| `TransactionSplitStore` | `latitude`, `longitude`, `zoom_level` | 200, stored. With only some of them, or with `null` in one: 200, no location. `ff3` [refuses this](architecture.md#request-validation) if a value would be lost. A latitude of 91 gives 422 |
| `TransactionSplitUpdate` | `latitude`, `longitude`, `zoom_level` | 200, changed. Three times `null` removes the location. If one is missing, or `latitude` or `longitude` is `null` but not all three are: 500, and `ff3` refuses it. `null` only in `zoom_level` stores 0. A split that the update adds is stored as in `TransactionSplitStore`. The range is not checked: 91 is stored as latitude |
| `TransactionStore` | `batch_submission` | `true` stores a journal that is not completed. Only such journals are processed by `batch finish` |
| `RuleTriggerUpdate` | `prohibited` | `true` negates the trigger. Without the field, reading a rule and sending it back turned `true` into `false` |
| `BillUpdate` | `order` | `3` on the first of four bills: 200, it is the third, and the second and third moved up. Without the field, the order stays. Used by `bills update` and `subscriptions update` |
| `AttachmentUpdate` | `attachable_type`, `attachable_id` | `"Budget"` with the ID of a budget: 200, the attachment moved from an account to the budget. The ID alone gives 422. The type alone: 200, no change, so `ff3` [refuses it](architecture.md#request-validation) |
| `AttachableType` | `Category` | 200 |
| `AttachableType` | `Transaction` | 200, but it needs the ID of a database row that the API never shows. The usable type is `TransactionJournal` with the `transaction_journal_id` |
| `AttachableType` | `Recurrence` | In `valid_attachment_models` of the server, but `IsValidAttachmentModel` has no case for it. Every ID gives 422 |

### Required body fields

`x-ff3-required` at the request body of an operation is our own extension. `ff3` refuses a body that lacks one of these
fields; `null` passes this check. `--print-fields` marks them as required. List only top-level fields whose values are
lost without an error when they are absent, because the message says so. A new entry refuses bodies that were accepted
before, so mark the commit as a breaking change. Also add it to the commands named under
[Accepted fields](reference.md#accepted-fields).

| Command | Field | Evidence |
| --- | --- | --- |
| `users update` | `role` | Without it, 200 and the role `demo` is gone. A later update with `"role": "demo"` does not bring it back |
| `users update` | `blocked` | Without it, 200 and a blocked user is unblocked, also if the body has a `role`. `null` gives 422 |
| `preferences store` | `data` | Without it, 200 with the ID 0, and an existing preference of that name is gone. `null` and an empty text do the same, and `ff3` [refuses them](architecture.md#request-validation) too. `false`, `0` and `[]` are stored. `language` and `locale` stay, and the answer is a 500. `preferences update` needs no entry: the server answers 422 |

### Fields without effect

The server accepts these body fields and flags and ignores them. The overlay removes them, so that `ff3` refuses them
instead of reporting success. Each field was sent with a value that differs from the stored one; the answer was 200.

| Command | Field | What the server does |
| --- | --- | --- |
| `budgets store`, `budgets update` | `order` | Puts a new budget last, and an update does not move it |
| `budgets store`, `budgets update` | `fire_webhooks` | Fires the webhooks with `false` too |
| `budgets store-limit`, `budgets update-limit` | `budget_id` | Uses the ID in the path |
| `budgets store-limit`, `budgets update-limit` | `period` | Stores no period |
| `budgets update-limit` | `created_at`, `updated_at`, `spent`, `pc_amount`, `object_has_currency_setting`, all `primary_currency_*`, and name, symbol and decimal places of the currency | Changes nothing. The currency is set by its ID or code |
| `exchange-rates update` | `from`, `to` | Keeps the two currencies |
| `link-types store` | `editable` | Always stores `true` |
| `piggy-banks store`, `piggy-banks update` | `active` | Stores `true`, and an update does not change it |
| `piggy-banks store` | `current_amount` | Stores 0. The field works in the items of `accounts` |
| `piggy-banks store`, `piggy-banks update` | `name` in `accounts`, for `store` also `id` | Reads `account_id` |
| `preferences store`, `users store`, `users update` | `created_at`, `updated_at` | Sets the times itself |
| `rules store`, `rules update` | `order` in `triggers` and `actions` | Numbers them by their position in the list |
| `transactions update` | `batch_submission` | Runs the rules at once, and the journal stays completed |
| `transactions update` | Name, symbol and decimal places of the currency, symbol and decimal places of the foreign currency | Changes nothing. The currencies are set by ID or code |
| `webhooks update` | `secret` | Keeps the secret |

The schemas of `link-types store`, `preferences store` and the two `users` commands also describe the answers. The
fields are missing there too, but `ff3` passes answers on unread, so its output still has them.

With these flags, the answer was the same as without them, apart from the page number in `meta`:

| Command | Flag | What the server does |
| --- | --- | --- |
| `exchange-rates get`, `exchange-rates get-on-date`, `tags get` | `--limit`, `--page` | Returns one object |
| `search accounts` | `--limit`, `--page` | Returns all results on one page |
| `rule-groups test` | `--limit`, `--search-limit`, `--triggered-limit` | Returns all transactions |
| `rule-groups test` | `--page` | Returns all transactions for every page |

### Answers

`currencies set-primary`: the spec says 204, the server answers 200 with the currency. The command would work without
the correction, but its help would announce no output.

### Summaries

The help shows the summary of the spec. `users delete`: the spec says only `Delete a user.` The server also deletes all
accounts, transactions, categories, tags, budgets, bills, rules, webhooks and preferences of the user. On PostgreSQL and
MariaDB the rows are gone, without a `deleted_at`; on SQLite most of them stay, but Firefly III cannot reach them.

## IDs

The spec describes most IDs as any other text. `ff3` recognises them by their names (`internal/adapter/firefly/id.go`)
and refuses what has other characters than digits. A body field is an ID if it is called `id` or ends in `_id`, but for
`external_id`, `sepa_ct_id` and `sepa_batch_id`, which hold the IDs of other systems. Path arguments and query
parameters with IDs are listed one by one, because their names do not tell: `tags[]` in the query holds IDs, `tags` in a
body holds names.

For a new name, look up in `app/Api/V1/Requests` of the server how it converts the value, and add the name to
`bodyNames` or `queryNames` in `id_internal_test.go`:

- With `(int)`, `convertInteger` or `integerFromValue`, or with a rule such as `exists:accounts,id`, it is an ID. If the
  tests still fail, add the name to `isBodyID` or `isQueryID`, or to `isQueryIDList` if one text holds several IDs.
- With `clearString`, it is free text. If the name ends in `_id`, add it to the exceptions in `isBodyID`.

No test notices a new body field with an ID and another kind of name, such as `account` or `owner`. Look for these
yourself among the new fields of an upgrade.

| Field | Evidence |
| --- | --- |
| `source_id`, `destination_id` | `"1e1"` books on the account 10 |
| `budget_id`, `category_id`, `bill_id` | `"abc"` removes the budget. `""` and `null` remove all three, `"0"` the budget and the bill |
| `id` of a transaction of a recurrence | `"abc"`, `"0"`, `""`, `null` and an unknown number match no transaction. If all transactions are in the list, the entry is added. If one transaction and this entry are left over, the server takes them for each other; only if the recurrence has no other transaction, it refuses all but `""` and `null` with 422. Otherwise it deletes the transactions that are not in the list and stores the entry as a new one |
| `transaction_journal_id` | `"0"` adds a split |
| `object_group_id` | The server does not check it for bills: `"abc"` and `"0"` remove the group. `"0"` also removes the one of an account |
| `rule_group_id`, `account_id`, `attachable_id`, `link_type_id`, `inward_id`, `outward_id`, `piggy_bank_id`, `currency_id` and the other fields for currencies | Converted with `(int)` (source). On MariaDB, `12abc` is found as 12 in many of them |
| `--accounts` of `data export-transactions` | `abc` exports the transactions of all accounts. Spaces around an ID and empty entries are skipped |
| `--accounts` and the other lists of `insight` | 0 and negative values are dropped. Without another one, there is no filter |
| The same filters | An ID that does not exist, or an account of a type that the report does not take, is dropped in the same way. `ff3` [looks them up](architecture.md#lookups) |

## Differences without a correction

The code works around some of them; the reasons are in [Architecture](architecture.md#request-validation). Errors of
the server that a user has to know are in [Known limits](known-limits.md). Each of them has a contract test that expects
it.

A flag that the server ignores is removed with the overlay and listed in `noEffectQueries` in
`test/e2e/no-effect_test.go`. `knownIgnored` in `test/e2e/drift_test.go` is for a flag that has to stay although the
server ignores it, with the reason; at the moment there is none. Both tests fail if the server starts to read a flag.

### Transaction types

Without `--type`, `transactions list` sends `type=default`: withdrawals, deposits and transfers. The code is
`queryDefault` in `internal/adapter/firefly/meta.go`. Without `type`, 6.7.25 answers 200 with an empty list, see
[issue 13595](https://github.com/firefly-iii/firefly-iii/issues/13595). The case `the API lists nothing without type` of
the contract test `transactions` fails once that is fixed. Keep the default then: the fix in the branch `develop` returns
every type, also opening balances (source).

### Required fields

Several schemas require fields that they do not define: `BudgetLimitStore` and `PiggyBankAccountStore` because the
overlay removes the field, the others by mistake of the spec. `ff3` does not check the `required` lists of the spec, only
the [fields that the overlay lists](#required-body-fields), so this blocks no request. `--print-fields` marks only
defined fields as required, so it leaves these out. A check of the lists can be added when none of them is left:

| Schema | Requires, but does not define | Server |
| --- | --- | --- |
| `AccountUpdate` | `type` | 200 without it. With it, the server also requires `account_role` |
| `BudgetLimitStore` | `budget_id` | 200 without it; the budget is in the path |
| `CurrencyExchangeRateStore` | `rates` | Wants the defined `rate`; `rates` alone gives 422 |
| `CurrencyExchangeRateStoreByDate` | `date` | 200 without it; the date is in the path |
| `PiggyBankStore` | `account_id` | Wants `account_id` in the items of `accounts` |
| `PiggyBankAccountStore` | `id` | Wants `account_id`; `id` alone gives 422 |
| `PiggyBankAccountUpdate` | `id` | Wants the defined `account_id`; `id` alone gives 422 |
| `WebhookStore` | `trigger`, `response`, `delivery` | Wants the defined plurals; the singular fields give 422 |

The spec also requires fields that the server needs only in some cases. `sometimesRequired` in
`internal/adapter/firefly/shape.go` lists them with the reason, and `--print-fields` does not mark them. Each has an
contract test that leaves it out.

`TestStoreRequired` in `shape_internal_test.go` next to it fails if a new spec requires another field in one of the
commands it lists; the comparison of `--print-fields` with the spec cannot notice that. Send a request without the field.
If the server then stores a valid entry, add the field to `sometimesRequired`, to the function of the same name in
`cmd/internal/compose/help_integration_test.go`, and to the contract tests. Otherwise add it to the list of
`TestStoreRequired`.

The reverse exists too. These updates need fields that the spec does not require: `transactions` in
`recurrences update`, `triggers`, `responses` and `deliveries` in `webhooks update`, and `group_title` in
`transactions update` with several splits.

### Fields the spec lacks

`ff3` refuses a field that the spec lacks, also if the server reads it. Add an overlay action if a user needs it.

An update that leaves out a field that `get` returns and `update` refuses does not lose the stored value. This was
checked for all stored fields except the object group of a budget, `original_source` of a transaction and `members` of a
user group: no test could create a value for these.

The server accepts these fields, but ignores them, so they need no overlay action:

| Command | Field |
| --- | --- |
| `accounts update` | `type`: checked, but not changed |
| `bills store`, `subscriptions store` | `order` |
| `recurrences store`, `recurrences update` | Names instead of IDs, such as `source_name` and `category_name` |

## How spec and server are compared

`spec-routes` compares the routes of the running server with the spec and the overlay. `spec-params` looks for every
flag of `commands.golden` in the PHP source of the server. `search-operators` compares the operators in the
configuration of the server with `searchOperators` and `yesOrNoOperators` in `internal/adapter/firefly/search.go`; the
spec does not list them. All three are in `test/e2e/drift_test.go`. They do not notice

- a parameter that the server reads and the spec lacks. The source also contains names of other arrays, which would give
  hundreds of wrong findings;
- a difference in a request body. The tables on this page come from a comparison by hand: the validation rules of the
  server against the fields of the body types. Send a request before you act on a difference found this way.

`spec-params` can also fail although the server uses the flag, if it reads the parameter in an unusual way. Correct
`test/e2e/firefly/params.php`, or add the flag to `knownIgnored` with the reason. If the server
really ignores the flag, remove it with the overlay.
