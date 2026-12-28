//go:build e2e

package e2e_test

import (
	"encoding/csv"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	// destroyObjects is the value list of the query enum DataDestroyObject, the --objects flag of `data destroy`, in
	// spec order.
	destroyObjects = "not_assets_liabilities, budgets, bills, piggy_banks, rules, recurring, categories, tags, " +
		"object_groups, accounts, asset_accounts, expense_accounts, revenue_accounts, liabilities, transactions, " +
		"withdrawals, deposits, transfers"
	billExportHeader = "user_id,bill_id,created_at,updated_at,currency_code,name,amount_min,amount_max,date," +
		"repeat_freq,skip,active"
	piggyExportHeader = "user_id,piggy_bank_id,created_at,updated_at,account_name,account_type,name,currency_code," +
		"target_amount,current_amount,start_date,target_date,order,active"
	transactionExportHeader = "user_id,group_id,journal_id,created_at,updated_at,group_title,type,currency_code," +
		"amount,foreign_currency_code,foreign_amount,primary_currency_code,pc_amount,pc_foreign_amount,description," +
		"date,source_name,source_iban,source_type,destination_name,destination_iban,destination_type,reconciled," +
		"category,budget,bill,tags,notes,sepa_cc,sepa_ct_op,sepa_ct_id,sepa_db,sepa_country,sepa_ep,sepa_ci," +
		"sepa_batch_id,external_url,interest_date,book_date,process_date,due_date,payment_date,invoice_date," +
		"recurrence_id,internal_reference,bunq_payment_id,import_hash,import_hash_v2,external_id,original_source," +
		"recurrence_total,recurrence_count,recurrence_date"
)

// DataSuite covers the data group. The exports only read, so they run on the shared instance and look for the test's
// own rows. `data bulk-update-transactions`, `data destroy` and `data purge` change global state and run on one fresh
// instance (docs/development.md, "Writing end-to-end tests"), their usage errors included, so that a command that
// wrongly sends a request cannot hurt another test.
type DataSuite struct {
	groupSuite
}

// export is one of the exports without filters.
type export struct {
	// verb is the command, path the endpoint below /v1/data/export/.
	verb, path string
	// header is the header line of the CSV file.
	header string
	// store creates an object on f through the API and returns its id and the values of its first row by column
	// name; where a name occurs twice, the first column counts.
	store func(f *firefly) (string, map[string]string)
}

// exports returns the exports without filters except export-piggies, which 6.7.23 cannot answer (see TestMutations).
func (s *DataSuite) exports() []export {
	exportBill := func(group string) func(f *firefly) (string, map[string]string) {
		return func(f *firefly) (string, map[string]string) {
			id, name := s.storeBill(f, group, "2027-01-05")

			return id, map[string]string{
				"name": name, "currency_code": seededPrimaryCurrency, "date": "2027-01-05", "repeat_freq": "monthly",
			}
		}
	}

	return []export{
		{
			verb: "export-accounts", path: "accounts",
			header: "user_id,account_id,created_at,updated_at,type,name,virtual_balance,iban,number,active," +
				"currency_code,role,cc_type,cc_payment_date,in_net_worth,interest,interest_period",
			// The name needs CSV quoting and holds characters outside ASCII.
			store: func(f *firefly) (string, map[string]string) {
				name := `e2e "quoted", Zürich € ` + randomSuffix()
				body := s.jsonBody(map[string]string{"name": name, "type": "asset", "account_role": "defaultAsset"})
				id := s.str(s.apiStore(f, "/v1/accounts", body), "id")

				return id, map[string]string{
					"name": name, "type": "Asset account", "role": "defaultAsset",
					"currency_code": seededPrimaryCurrency,
				}
			},
		},
		{verb: "export-bills", path: "bills", header: billExportHeader, store: exportBill("bills")},
		{
			verb: "export-budgets", path: "budgets",
			header: "user_id,budget_id,name,active,order,start_date,end_date,currency_code,amount",
			store: func(f *firefly) (string, map[string]string) {
				id := s.storeBudget(f)
				s.storeBudgetLimit(f, id, "2027-01-01", "2027-01-31", "12.5")

				return id, map[string]string{
					"name":       s.str(s.apiData(f, "/v1/budgets/"+id), "attributes", "name"),
					"start_date": "2027-01-01", "end_date": "2027-01-31", "currency_code": seededPrimaryCurrency,
				}
			},
		},
		{
			verb: "export-categories", path: "categories",
			header: "user_id,category_id,created_at,updated_at,name",
			store: func(f *firefly) (string, map[string]string) {
				name := "e2e category " + randomSuffix()

				return s.str(s.apiStore(f, "/v1/categories", `{"name":"`+name+`"}`), "id"),
					map[string]string{"name": name}
			},
		},
		{
			verb: "export-recurring", path: "recurring",
			header: "user_id,recurrence_id,row_contains,created_at,updated_at,type,title,description,first_date," +
				"repeat_until,latest_date,repetitions,apply_rules,active,type,moment,skip,weekend,currency_code," +
				"foreign_currency_code,source_name,source_type,destination_name,destination_type,amount," +
				"foreign_amount,category,budget,piggy_bank,tags",
			store: func(f *firefly) (string, map[string]string) {
				id, title := s.storeRecurrence(f)

				return id, map[string]string{
					"row_contains": "recurrence", "type": "Withdrawal", "title": title,
					"first_date": "2030-01-01", "repeat_until": "2030-12-31",
				}
			},
		},
		{
			verb: "export-rules", path: "rules",
			header: "user_id,rule_id,row_contains,created_at,updated_at,group_id,title,description,order,active," +
				"stop_processing,strict,trigger_type,trigger_value,trigger_order,trigger_active," +
				"trigger_stop_processing,action_type,action_value,action_order,action_active,action_stop_processing",
			// 6.7.23 shifts the columns after group_id: title holds the title of the group, description the title of
			// the rule. Only the columns before that are asserted.
			store: func(f *firefly) (string, map[string]string) {
				group := s.storeRuleGroup(f)

				return s.storeRule(f, group, randomSuffix(), "e2e notes"),
					map[string]string{"row_contains": "rule", "group_id": group}
			},
		},
		{
			verb: "export-subscriptions", path: "subscriptions", header: billExportHeader,
			store: exportBill("subscriptions"),
		},
		{
			verb: "export-tags", path: "tags",
			header: "user_id,tag_id,created_at,updated_at,tag,date,description",
			store: func(f *firefly) (string, map[string]string) {
				tag := "e2e tag " + randomSuffix()
				body := s.jsonBody(map[string]string{"tag": tag, "description": "Größe, 5 €"})

				return s.str(s.apiStore(f, "/v1/tags", body), "id"),
					map[string]string{"tag": tag, "description": "Größe, 5 €"}
			},
		},
	}
}

// exportVerbs returns the ten exports, whose answer is a file.
func exportVerbs() []string {
	return []string{
		"export-accounts", "export-bills", "export-budgets", "export-categories", "export-piggies",
		"export-recurring", "export-rules", "export-subscriptions", "export-tags", "export-transactions",
	}
}

// requireCSV requires exit code 0, nothing on stderr and a CSV file with the header line on stdout, and returns its
// rows without the header.
func (s *DataSuite) requireCSV(res dockerResult, header string) [][]string {
	s.T().Helper()

	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)
	s.Require().Empty(res.stderr)
	line, _, _ := strings.Cut(res.stdout, "\n")
	s.Require().Equal(header, line, "header line")
	reader := csv.NewReader(strings.NewReader(res.stdout))
	// 6.7.23 writes some rows with fewer fields than the header, such as those of transactions and recurrences.
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	s.Require().NoError(err, "parse CSV:\n%s", res.stdout)

	return rows[1:]
}

// requireSameBytes requires exit code 0 and that the output of an export is byte for byte the answer of
// GET /api/v1/data/export/+path on f, read through the API.
func (s *DataSuite) requireSameBytes(f *firefly, path string, res dockerResult) {
	s.T().Helper()

	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)
	status, want := s.raw(f, http.MethodGet, "/v1/data/export/"+path, nil)
	s.Require().Equal(http.StatusOK, status, "export %s", path)
	s.Require().Equal(string(want), res.stdout, "the export must be byte-exact")
}

// column returns the value of the first column name of header in row.
func (s *DataSuite) column(header string, row []string, name string) string {
	s.T().Helper()

	i := slices.Index(strings.Split(header, ","), name)
	s.Require().GreaterOrEqual(i, 0, "no column %s in %s", name, header)
	s.Require().Less(i, len(row), "no field %s in the row %v", name, row)

	return row[i]
}

// TestExports covers the exports without filters. The CLI runs in a container without a terminal, so its stdout is a
// pipe: what the tests read is what the next program in a pipe gets.
func (s *DataSuite) TestExports() {
	shared := s.env.shared

	for _, export := range s.exports() {
		s.Run(export.verb+" prints the CSV file unchanged, with the own object", func() {
			id, want := export.store(shared)

			res := s.run(shared, "data", export.verb)

			rows := s.requireCSV(res, export.header)
			i := slices.IndexFunc(rows, func(row []string) bool { return row[1] == id })
			s.Require().GreaterOrEqual(i, 0, "no row with the id %s in:\n%s", id, res.stdout)
			got := map[string]string{}
			for name := range want {
				got[name] = s.column(export.header, rows[i], name)
			}
			s.Equal(want, got)
			s.requireSameBytes(shared, export.path, res)
		})

		s.Run(export.verb+" --type csv prints the same file", func() {
			s.requireSameBytes(shared, export.path, s.run(shared, "data", export.verb, "--type", "csv"))
		})
	}

	s.Run("a type outside the enum is a usage error", func() {
		s.requireUsage(s.run(shared, "data", "export-tags", "--type", "xls"),
			`error: usage error: data export-tags: --type: invalid value "xls", expected one of csv`)
	})

	s.Run("a positional argument is a usage error", func() {
		s.requireUsage(s.run(shared, "data", "export-tags", "out.csv"),
			`error: usage error: data export-tags: unexpected argument "out.csv", see 'ff3 help data export-tags'`)
	})

	s.Run("a wrong token is unauthorized and prints nothing on stdout", func() {
		res := s.runWith(shared, cliInput{env: map[string]string{"FIREFLY_TOKEN": "wrong"}}, "data", "export-tags")

		s.requireFailure(res, 1, `(?m)^error: firefly api: unauthorized: Unauthenticated\.; check FIREFLY_TOKEN$`)
	})

	for _, verb := range exportVerbs() {
		s.Run(verb+" --batch is a usage error", func() {
			s.requireUsage(s.run(shared, "data", verb, "--batch"),
				"error: usage error: data "+verb+": --batch not supported, see 'ff3 help data "+verb+"'")
		})
	}
}

// TestExportTransactions books three withdrawals of two own accounts in 2041, which no other test uses.
func (s *DataSuite) TestExportTransactions() {
	shared := s.env.shared
	first, second, shop := s.storeAccount(shared), s.storeAccount(shared), s.storeExpenseAccount(shared)
	category := "e2e category " + randomSuffix()
	s.book(shared,
		booking{"withdrawal", first, shop, "2041-03-05", "12.5", map[string]any{
			"description": "e2e export, first", "category_name": category,
		}},
		booking{"withdrawal", second, shop, "2041-03-06", "3", map[string]any{"description": "e2e export, second"}},
		booking{"withdrawal", first, shop, "2041-04-07", "7", map[string]any{"description": "e2e export, later"}},
	)
	// export runs export-transactions from start to end with further flags; descriptions returns the descriptions of
	// its rows, sorted.
	export := func(start, end string, flags ...string) dockerResult {
		args := append([]string{"data", "export-transactions", "--start", start, "--end", end}, flags...)

		return s.run(shared, args...)
	}
	descriptions := func(res dockerResult) []string {
		rows := s.requireCSV(res, transactionExportHeader)
		got := make([]string, 0, len(rows))
		for _, row := range rows {
			got = append(got, s.column(transactionExportHeader, row, "description"))
		}
		slices.Sort(got)

		return got
	}

	s.Run("export-transactions prints the transactions of the period", func() {
		res := export("2041-03-01", "2041-03-31")

		s.Equal([]string{"e2e export, first", "e2e export, second"}, descriptions(res))
		s.requireSameBytes(shared, "transactions?start=2041-03-01&end=2041-03-31", res)
	})

	s.Run("--start and --end move the period", func() {
		s.Equal([]string{"e2e export, later", "e2e export, second"}, descriptions(export("2041-03-06", "2041-04-30")))
	})

	// The server writes a quote before a negative amount, so that a spreadsheet does not read it as a formula.
	s.Run("--accounts with one id prints only the transactions of that account", func() {
		rows := s.requireCSV(export("2041-03-01", "2041-03-31", "--accounts", first), transactionExportHeader)

		s.Require().Len(rows, 1)
		got := map[string]string{}
		for _, name := range []string{"type", "currency_code", "amount", "description", "date", "category"} {
			got[name] = s.column(transactionExportHeader, rows[0], name)
		}
		s.Equal(map[string]string{
			"type": "Withdrawal", "currency_code": seededPrimaryCurrency, "amount": "'-12.50",
			"description": "e2e export, first", "date": "2041-03-05T00:00:00+00:00", "category": category,
		}, got)
	})

	s.Run("--accounts with a comma-separated list prints the transactions of these accounts only", func() {
		third := s.storeAccount(shared)
		s.book(shared, booking{"withdrawal", third, shop, "2041-06-07", "1", map[string]any{
			"description": "e2e export, third",
		}})
		s.book(shared, booking{"withdrawal", first, shop, "2041-06-07", "1", map[string]any{
			"description": "e2e export, first",
		}})
		s.book(shared, booking{"withdrawal", second, shop, "2041-06-07", "1", map[string]any{
			"description": "e2e export, second",
		}})

		res := export("2041-06-01", "2041-06-30", "--type", "csv", "--accounts", first+","+second)

		s.Equal([]string{"e2e export, first", "e2e export, second"}, descriptions(res))
	})

	s.Run("a period without transactions prints the header only", func() {
		s.Empty(descriptions(export("2041-05-01", "2041-05-31")))
	})

	s.Run("export-transactions without --start and --end is a usage error", func() {
		s.requireUsage(s.run(shared, "data", "export-transactions"),
			missingFlagsLine("data export-transactions", "flags --start, --end"))
	})

	s.Run("export-transactions without --end is a usage error", func() {
		s.requireUsage(s.run(shared, "data", "export-transactions", "--start", "2041-03-01"),
			missingFlagsLine("data export-transactions", "flag --end"))
	})

	s.Run("dates that the server rejects are reported with the field messages, and nothing is on stdout", func() {
		res := export("2041-03-31", "2041-03-01")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The start must be a date before end\. `+
			`\(and 1 more error\)\n`+
			`  end: The end must be a date after start\.\n`+
			`  start: The start must be a date before end\.$`)
	})

	// The server drops what is no account ID; without any left it exports the transactions of all accounts.
	s.Run("--accounts that is no list of IDs exits 2 and prints nothing", func() {
		for _, value := range []string{
			"abc", first + "abc", "-" + first, "+" + first, first + ".5", first + " " + second, first + ";" + second,
			first + ",abc", ",", "9223372036854775808",
		} {
			s.requireFailure(export("2041-03-01", "2041-03-31", "--accounts", value), 2,
				`(?m)^error: usage error: data export-transactions: --accounts: invalid value `+
					regexp.QuoteMeta(strconv.Quote(value))+`, expected `)
		}
	})

	s.Run("--accounts takes IDs with leading zeros", func() {
		s.Equal([]string{"e2e export, first"}, descriptions(export("2041-03-01", "2041-03-31", "--accounts", "0"+first)))
	})

	// The flag holds a comma-separated list in one value; with a second one the server would drop the first.
	s.Run("--accounts given twice is a usage error", func() {
		s.requireUsage(export("2041-03-01", "2041-03-31", "--accounts", first, "--accounts", second),
			"error: usage error: data export-transactions: --accounts given more than once, "+
				"see 'ff3 help data export-transactions'")
	})
}

// bulkQuery returns the --query of `data bulk-update-transactions` that moves the transactions of the account from to
// the account to. The server takes the ids as numbers only.
func bulkQuery(from, to string) string {
	return `{"where":{"account_id":` + from + `},"update":{"account_id":` + to + `}}`
}

// sourceID returns the id of the source account of the transaction group id on f, read through the API.
func (s *DataSuite) sourceID(f *firefly, id string) string {
	s.T().Helper()

	splits := s.items(s.apiData(f, "/v1/transactions/"+id), "attributes", "transactions")

	return s.str(splits[0], "source_id")
}

// TestMutations uses one fresh instance for every command that changes global state. The commands run in written
// order: the export of piggy banks needs an instance without piggy banks, and destroy and purge come last.
func (s *DataSuite) TestMutations() {
	fresh := s.env.fresh(s.T())

	s.Run("export-piggies without piggy banks prints the header only", func() {
		res := s.run(fresh, "data", "export-piggies", "--type", "csv")

		s.Empty(s.requireCSV(res, piggyExportHeader))
		s.requireSameBytes(fresh, "piggy-banks", res)
	})

	// Upstream bug: 6.7.23 reads the account of a piggy bank, which has several, and answers 500.
	// If a later image fixes it, this test fails and is changed to a row like in TestExports.
	s.Run("export-piggies with a piggy bank is a server error", func() {
		s.storePiggyBank(fresh, s.storeAccount(fresh))

		s.requireFailure(s.run(fresh, "data", "export-piggies"), 1, `(?m)^error: firefly api: server error: `+
			`Internal Firefly III Exception: \[b\] Piggy bank repetitions are EOL\.$`)
	})

	s.bulkUpdate(fresh)
	s.destroy(fresh)
	s.purge(fresh)
}

// bulkUpdate is the part of TestMutations for `data bulk-update-transactions`.
func (s *DataSuite) bulkUpdate(fresh *firefly) {
	s.T().Helper()

	from, to, other := s.storeAccount(fresh), s.storeAccount(fresh), s.storeAccount(fresh)
	moved, _ := s.storeTransaction(fresh, withdrawal(from, "e2e bulk "+randomSuffix(), "2027-05-01", "5"))
	kept, _ := s.storeTransaction(fresh, withdrawal(other, "e2e bulk "+randomSuffix(), "2027-05-01", "6"))
	update := func(query string) dockerResult {
		return s.run(fresh, "data", "bulk-update-transactions", "--query", query)
	}

	s.Run("bulk-update-transactions rejects a query with an unknown key and changes nothing", func() {
		res := update(`{"where":{"account_id":` + from + `},"update":{"category_id":2}}`)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: JSON contains an invalid key for the `+
			`"update"-clause\n  query: JSON contains an invalid key for the "update"-clause$`)
		s.Equal(from, s.sourceID(fresh, moved))
	})

	// ff3 does not check whether the query is JSON. In the form with "=", a switch in it reaches the server too, which
	// has only an exception for invalid JSON.
	s.Run("bulk-update-transactions with a query that is no JSON is a server error and changes nothing", func() {
		valid := bulkQuery(from, to)
		for _, query := range []string{"nonsense", valid + " " + dryRun, valid + " " + confirmFlag} {
			res := s.run(fresh, "data", "bulk-update-transactions", "--query="+query)

			s.requireFailure(res, 1, `(?m)^error: firefly api: server error: Internal Firefly III Exception: Syntax error `)
			s.Equal(from, s.sourceID(fresh, moved), query)
		}
	})

	s.Run("bulk-update-transactions rejects accounts of different types and changes nothing", func() {
		res := update(bulkQuery(from, s.storeExpenseAccount(fresh)))

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: Your query contains accounts of different types`)
		s.Equal(from, s.sourceID(fresh, moved))
	})

	s.Run("bulk-update-transactions moves the transactions of the account, no others, and prints nothing", func() {
		res := update(bulkQuery(from, to))

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Equal(to, s.sourceID(fresh, moved), "the transaction must move")
		s.Equal(other, s.sourceID(fresh, kept), "the transaction of the other account must not move")
	})

	s.Run("bulk-update-transactions --batch takes the query as a string and reports each result", func() {
		envelope := func(query string) string {
			return s.jsonBody(map[string]any{"query": map[string]string{"query": query}}) + "\n"
		}

		res := s.runWith(fresh, cliInput{stdin: envelope(bulkQuery(to, other)) + envelope(`{"where":{}}`)},
			"data", "bulk-update-transactions", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 2, res.stdout)
		s.Equal("ok", lines[0].Result)
		s.Equal("empty", lines[0].Kind)
		s.Equal("failed", lines[1].Result)
		s.Equal("rejected", lines[1].Kind)
		s.Equal(map[string][]string{"query": {`Array is missing "update"-clause`}}, lines[1].Fields)
		s.Equal(other, s.sourceID(fresh, moved), "the transaction must move")
	})

	s.Run("bulk-update-transactions without --query is a usage error", func() {
		s.requireUsage(s.run(fresh, "data", "bulk-update-transactions"),
			missingFlagsLine("data bulk-update-transactions", "flag --query"))
	})
}

// unconfirmedLine returns the usage error line of the command `group verb` without the `--yes` that it needs.
func unconfirmedLine(command string) string {
	return "error: usage error: " + command + ": needs --yes, because it deletes data in bulk, see 'ff3 help " +
		command + "'"
}

// objectLists maps the kinds of objects that `data destroy` removes to their list endpoints below /v1/.
func objectLists() map[string]string {
	return map[string]string{
		"account": "accounts", "bill": "bills", "budget": "budgets", "category": "categories",
		"object group": "object-groups", "piggy bank": "piggy-banks", "recurrence": "recurrences", "rule": "rules",
		"rule group": "rule-groups", "tag": "tags", "transaction": "transactions",
	}
}

// objects returns every object of the owner on f as "<kind> <id>", read through the API and sorted.
func (s *DataSuite) objects(f *firefly) []string {
	s.T().Helper()

	all := []string{}
	for kind, path := range objectLists() {
		for _, id := range s.ids(s.apiAll(f, "/v1/"+path, nil)) {
			all = append(all, kind+" "+id)
		}
	}
	slices.Sort(all)

	return all
}

// storeObjects creates one set of objects on f through the API and returns them by name as "<kind> <id>", the form of
// [DataSuite.objects]. The accounts named unused and the loan have no transaction; the recurrence uses the asset and
// the expense account, the piggy bank the asset account.
func (s *DataSuite) storeObjects(f *firefly) map[string]string {
	s.T().Helper()

	account := func(name, fields string) string {
		body := `{"name":"e2e ` + name + ` ` + randomSuffix() + `",` + fields + `}`

		return s.str(s.apiStore(f, "/v1/accounts", body), "id")
	}
	const asset = `"type":"asset","account_role":"defaultAsset"`
	source, target := account("asset", asset), account("second asset", asset)
	shop, employer := account("expense", `"type":"expense"`), account("revenue", `"type":"revenue"`)
	billBody := bill(newBillName(), "2027-01-05")
	billBody["object_group_title"] = "e2e object group " + randomSuffix()
	storedBill := s.apiStore(f, "/v1/bills", s.jsonBody(billBody))
	ruleGroup := s.storeRuleGroup(f)
	transaction := func(kind, from, to string) string {
		group, _ := s.storeTransaction(f, map[string]any{"transactions": []any{map[string]any{
			"type": kind, "description": "e2e " + kind, "date": "2027-06-01", "amount": "2",
			"source_id": from, "destination_id": to,
		}}})

		return group
	}

	return map[string]string{
		"asset":          "account " + source,
		"second asset":   "account " + target,
		"unused asset":   "account " + account("unused asset", asset),
		"expense":        "account " + shop,
		"unused expense": "account " + account("unused expense", `"type":"expense"`),
		"revenue":        "account " + employer,
		"unused revenue": "account " + account("unused revenue", `"type":"revenue"`),
		"loan": "account " + account("loan", `"type":"liability","liability_type":"loan",`+
			`"liability_direction":"debit","interest":"0","interest_period":"monthly"`),
		"bill":         "bill " + s.str(storedBill, "id"),
		"object group": "object group " + s.str(storedBill, "attributes", "object_group_id"),
		"budget":       "budget " + s.storeBudget(f),
		"category":     "category " + s.str(s.apiStore(f, "/v1/categories", `{"name":"e2e category"}`), "id"),
		"tag":          "tag " + s.str(s.apiStore(f, "/v1/tags", `{"tag":"e2e tag `+randomSuffix()+`"}`), "id"),
		"piggy bank":   "piggy bank " + s.storePiggyBank(f, source),
		"rule group":   "rule group " + ruleGroup,
		"rule":         "rule " + s.storeRule(f, ruleGroup, randomSuffix(), "e2e notes"),
		"recurrence": "recurrence " + s.str(s.apiStore(f, "/v1/recurrences",
			s.jsonBody(recurrence("e2e recurrence "+randomSuffix(), source, shop))), "id"),
		"withdrawal": "transaction " + transaction("withdrawal", source, shop),
		"deposit":    "transaction " + transaction("deposit", employer, source),
		"transfer":   "transaction " + transaction("transfer", source, target),
	}
}

// destroyAll removes every object of the owner on f through the API, not the CLI, so that a case starts empty.
func (s *DataSuite) destroyAll(f *firefly) {
	s.T().Helper()

	for _, objects := range []string{
		"accounts", "budgets", "bills", "rules", "categories", "tags", "object_groups",
	} {
		status, res := s.api(f, http.MethodDelete, "/v1/data/destroy?objects="+objects, "")
		s.Require().Equal(http.StatusNoContent, status, "destroy %s: %v", objects, res)
	}
	s.Require().Empty(s.objects(f), "no object may be left")
}

// destroy is the part of TestMutations for `data destroy`. Every case destroys one kind of object of a whole set and
// compares all objects of the instance before and after: exactly the named ones must be gone.
func (s *DataSuite) destroy(fresh *firefly) {
	s.T().Helper()

	for _, tc := range []struct {
		objects string
		unused  bool
		gone    []string
	}{
		{objects: "budgets", gone: []string{"budget"}},
		{objects: "bills", gone: []string{"bill"}},
		{objects: "piggy_banks", gone: []string{"piggy bank"}},
		{objects: "rules", gone: []string{"rule group", "rule"}},
		{objects: "recurring", gone: []string{"recurrence"}},
		{objects: "categories", gone: []string{"category"}},
		{objects: "tags", gone: []string{"tag"}},
		{objects: "object_groups", gone: []string{"object group"}},
		{objects: "withdrawals", gone: []string{"withdrawal"}},
		{objects: "deposits", gone: []string{"deposit"}},
		{objects: "transfers", gone: []string{"transfer"}},
		{objects: "transactions", gone: []string{"withdrawal", "deposit", "transfer"}},
		{objects: "liabilities", gone: []string{"loan"}},
		{objects: "expense_accounts", unused: true, gone: []string{"unused expense"}},
		{objects: "revenue_accounts", unused: true, gone: []string{"unused revenue"}},
		{objects: "asset_accounts", unused: true, gone: []string{"unused asset"}},
		{objects: "not_assets_liabilities", unused: true, gone: []string{"unused expense", "unused revenue"}},
		{objects: "accounts", unused: true, gone: []string{
			"unused asset", "unused expense", "unused revenue", "loan",
		}},
		// An account takes its transactions, recurrences and piggy banks with it.
		{objects: "expense_accounts", gone: []string{"expense", "unused expense", "withdrawal", "recurrence"}},
		{objects: "revenue_accounts", gone: []string{"revenue", "unused revenue", "deposit"}},
		{objects: "asset_accounts", gone: []string{
			"asset", "second asset", "unused asset", "withdrawal", "deposit", "transfer", "recurrence", "piggy bank",
		}},
		{objects: "not_assets_liabilities", gone: []string{
			"expense", "unused expense", "revenue", "unused revenue", "withdrawal", "deposit", "recurrence",
		}},
		{objects: "accounts", gone: []string{
			"asset", "second asset", "unused asset", "expense", "unused expense", "revenue", "unused revenue", "loan",
			"withdrawal", "deposit", "transfer", "recurrence", "piggy bank",
		}},
	} {
		args := []string{"data", "destroy", confirmFlag, "--objects", tc.objects}
		if tc.unused {
			args = append(args, "--unused")
		}
		s.Run(strings.Join(args[1:], " ")+" removes exactly the selected objects and prints nothing", func() {
			s.destroyAll(fresh)
			objects := s.storeObjects(fresh)
			s.Require().Equal(slices.Sorted(maps.Values(objects)), s.objects(fresh), "precondition: one set of objects")
			for _, gone := range tc.gone {
				s.Require().Contains(objects, gone)
				delete(objects, gone)
			}

			res := s.run(fresh, args...)

			s.Require().Zero(res.exitCode, res.stderr)
			s.Empty(res.stdout)
			s.Equal(slices.Sorted(maps.Values(objects)), s.objects(fresh), "the objects that were not selected")
		})
	}

	s.Run("destroy --batch reports each envelope, and an invalid line destroys nothing", func() {
		s.destroyAll(fresh)
		objects := s.storeObjects(fresh)
		stdin := `{"query":{"objects":"expense_accounts","unused":true}}` + "\n" +
			`{"query":{"objects":"everything"}}` + "\n" + `{"query":{"objects":"tags"}}` + "\n"

		res := s.runWith(fresh, cliInput{stdin: stdin}, "data", "destroy", confirmFlag, "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("empty", lines[i].Kind)
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal(`query objects: invalid value "everything", expected one of `+destroyObjects, lines[1].Error)
		delete(objects, "unused expense")
		delete(objects, "tag")
		s.Equal(slices.Sorted(maps.Values(objects)), s.objects(fresh))
	})

	s.Run("destroy without --yes is a usage error and destroys nothing, also with --batch", func() {
		s.destroyAll(fresh)
		s.storeObjects(fresh)
		before := s.objects(fresh)

		s.requireUsage(s.run(fresh, "data", "destroy", "--objects", "tags"), unconfirmedLine("data destroy"))
		s.requireUsage(s.runWith(fresh, cliInput{stdin: `{"query":{"objects":"tags"}}` + "\n"},
			"data", "destroy", "--batch"), unconfirmedLine("data destroy"))
		s.Equal(before, s.objects(fresh))
	})

	s.Run("destroy --dry-run needs no --yes, prints the request and destroys nothing, also with --batch", func() {
		s.destroyAll(fresh)
		s.storeObjects(fresh)
		before := s.objects(fresh)

		s.requirePlanned(s.run(fresh, "data", "destroy", dryRun, "--objects", "expense_accounts", "--unused"),
			`{"command":"data destroy","result":"planned","path":{},`+
				`"query":{"objects":"expense_accounts","unused":"true"}}`)
		res := s.runWith(fresh, cliInput{stdin: `{"query":{"objects":"tags"}}` + "\n"},
			"data", "destroy", dryRun, "--batch")
		s.Require().Zero(res.exitCode, res.stderr)
		s.Equal([]batchLine{plannedLine(1)}, s.batch(res))
		s.Equal(before, s.objects(fresh))
	})

	s.Run("destroy with an unknown object, no object or an extra argument is a usage error and destroys nothing", func() {
		s.destroyAll(fresh)
		s.storeObjects(fresh)
		before := s.objects(fresh)

		s.requireUsage(s.run(fresh, "data", "destroy", confirmFlag, "--objects", "everything"),
			`error: usage error: data destroy: --objects: invalid value "everything", expected one of `+destroyObjects)
		s.requireUsage(s.run(fresh, "data", "destroy", confirmFlag), missingFlagsLine("data destroy", "flag --objects"))
		s.requireUsage(s.run(fresh, "data", "destroy", confirmFlag, "--objects", "tags", "--objects", "bills"),
			"error: usage error: data destroy: --objects given more than once, see 'ff3 help data destroy'")
		s.requireUsage(s.run(fresh, "data", "destroy", confirmFlag, "--objects", "tags", "x"),
			`error: usage error: data destroy: unexpected argument "x", see 'ff3 help data destroy'`)
		s.Equal(before, s.objects(fresh))
	})
}

// deletedCount returns how many transactions with the description exist on f, deleted ones included, read through the
// API.
func (s *DataSuite) deletedCount(f *firefly, description string) string {
	s.T().Helper()

	query := url.Values{"description": {description}, "include_deleted": {"true"}}
	status, res := s.api(f, http.MethodGet, "/v1/search/transactions/count?"+query.Encode(), "")
	s.Require().Equal(http.StatusOK, status, "count %s: %v", description, res)

	return s.jsonBody(s.field(res, "count"))
}

// purge is the part of TestMutations for `data purge`. The server only marks deleted objects as deleted. The API shows
// that for transactions alone, in the count with include_deleted, so they stand for all kinds of objects.
func (s *DataSuite) purge(fresh *firefly) {
	s.T().Helper()

	account := s.storeAccount(fresh)
	// storeDeleted stores a transaction, deletes it and returns its description.
	storeDeleted := func() string {
		description := "e2e deleted " + randomSuffix()
		id, _ := s.storeTransaction(fresh, withdrawal(account, description, "2027-07-01", "1"))
		status, res := s.api(fresh, http.MethodDelete, "/v1/transactions/"+id, "")
		s.Require().Equal(http.StatusNoContent, status, "delete transaction %s: %v", id, res)
		s.Require().Equal("1", s.deletedCount(fresh, description), "precondition: only marked as deleted")

		return description
	}

	s.Run("purge with an extra argument is a usage error and purges nothing", func() {
		deleted := storeDeleted()

		s.requireUsage(s.run(fresh, "data", "purge", confirmFlag, "x"),
			`error: usage error: data purge: unexpected argument "x", see 'ff3 help data purge'`)
		s.Equal("1", s.deletedCount(fresh, deleted))
	})

	s.Run("purge without --yes is a usage error and purges nothing, also with --batch", func() {
		deleted := storeDeleted()

		s.requireUsage(s.run(fresh, "data", "purge"), unconfirmedLine("data purge"))
		s.requireUsage(s.runWith(fresh, cliInput{stdin: "{}\n"}, "data", "purge", "--batch"),
			unconfirmedLine("data purge"))
		s.Equal("1", s.deletedCount(fresh, deleted))
	})

	s.Run("purge --dry-run needs no --yes, prints the request and purges nothing, also with --batch", func() {
		deleted := storeDeleted()

		s.requirePlanned(s.run(fresh, "data", "purge", dryRun),
			`{"command":"data purge","result":"planned","path":{},"query":{}}`)
		res := s.runWith(fresh, cliInput{stdin: "{}\n"}, "data", "purge", dryRun, "--batch")
		s.Require().Zero(res.exitCode, res.stderr)
		s.Equal([]batchLine{plannedLine(1)}, s.batch(res))
		s.Equal("1", s.deletedCount(fresh, deleted))
	})

	s.Run("purge removes the deleted transaction, keeps the other one and prints nothing", func() {
		deleted, kept := storeDeleted(), "e2e kept "+randomSuffix()
		keptID, _ := s.storeTransaction(fresh, withdrawal(account, kept, "2027-07-01", "1"))

		res := s.run(fresh, "data", "purge", confirmFlag)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Equal("0", s.deletedCount(fresh, deleted), "the deleted transaction must be gone")
		s.Equal("1", s.deletedCount(fresh, kept), "the other transaction must be kept")
		s.NotNil(s.apiData(fresh, "/v1/transactions/"+keptID), "the other transaction must be kept")
		s.NotNil(s.apiData(fresh, "/v1/accounts/"+account), "the account must be kept")
	})

	s.Run("purge --batch reports an empty result per envelope", func() {
		deleted := storeDeleted()

		res := s.runWith(fresh, cliInput{stdin: "{}\n"}, "data", "purge", confirmFlag, "--batch")

		s.Require().Zero(res.exitCode, res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 1, res.stdout)
		s.Equal("ok", lines[0].Result)
		s.Equal("empty", lines[0].Kind)
		s.Equal("0", s.deletedCount(fresh, deleted), "the deleted transaction must be gone")
	})

	s.Run("purge takes --batch and --yes after the file", func() {
		deleted := storeDeleted()
		in := cliInput{files: map[string]string{"purge.ndjson": "{}\n"}}
		file := inputPath("purge.ndjson")

		s.requireUsage(s.runWith(fresh, in, "data", "purge", file, "--batch"), unconfirmedLine("data purge"))
		s.Require().Equal("1", s.deletedCount(fresh, deleted), "without --yes nothing is purged")
		res := s.runWith(fresh, in, "data", "purge", file, "--batch", confirmFlag)

		s.Require().Zero(res.exitCode, res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 1, res.stdout)
		s.Equal("ok", lines[0].Result)
		s.Equal("0", s.deletedCount(fresh, deleted), "the deleted transaction must be gone")
	})
}

func (s *DataSuite) TestHelp() {
	shared := s.env.shared
	fileType := helpFlag{entry: "--type string", oneOf: "csv"}

	s.Run("help data lists the verbs of the group", func() {
		res := s.run(shared, "help", "data")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range append(exportVerbs(), "bulk-update-transactions", "destroy", "purge") {
			s.Contains(res.stdout, verb)
		}
	})

	for _, verb := range exportVerbs() {
		flags := []helpFlag{fileType}
		if verb == "export-transactions" {
			flags = []helpFlag{
				{entry: "--start string", required: true},
				{entry: "--end string", required: true},
				{entry: "--accounts string"},
				fileType,
			}
		}
		s.Run("help data "+verb+" lists the flags without --batch", func() {
			s.requireOperationHelp(s.run(shared, "help", "data", verb), operationHelp{
				usage: "Usage: ff3 [global flags] data " + verb + " [flags]",
				flags: flags,
			})
		})
	}

	s.Run("help data bulk-update-transactions lists the query as required", func() {
		s.requireOperationHelp(s.run(shared, "help", "data", "bulk-update-transactions"), operationHelp{
			usage:   "Usage: ff3 [global flags] data bulk-update-transactions [flags]",
			flags:   []helpFlag{{entry: "--query string", required: true}, batchFlag()},
			changes: true,
		})
	})

	s.Run("help data destroy lists the objects and the boolean without a type word", func() {
		s.requireOperationHelp(s.run(shared, "help", "data", "destroy"), operationHelp{
			usage: "Usage: ff3 [global flags] data destroy [flags]",
			flags: []helpFlag{
				{entry: "--objects string", oneOf: destroyObjects, required: true},
				{entry: "--unused"},
				batchFlag(),
			},
			changes: true,
			confirm: true,
		})
	})

	s.Run("help data purge lists no flags of the API", func() {
		s.requireOperationHelp(s.run(shared, "help", "data", "purge"), operationHelp{
			usage:   "Usage: ff3 [global flags] data purge [flags]",
			flags:   []helpFlag{batchFlag()},
			changes: true,
			confirm: true,
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "data", "frob"),
			`error: usage error: unknown command "data frob", see 'ff3 help data'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "data"), "error: usage error: no command given, see 'ff3 help data'")
	})
}
