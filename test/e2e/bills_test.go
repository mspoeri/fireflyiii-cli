//go:build e2e

package e2e_test

// billUpdateFields returns the body fields of `bills update` and `subscriptions update`, the properties of BillUpdate
// in the spec.
func billUpdateFields() []string {
	return []string{
		"active", "amount_max", "amount_min", "currency_code", "currency_id", "date", "end_date", "extension_date",
		"name", "notes", "object_group_id", "object_group_title", "repeat_freq", "skip",
	}
}

// billRepeatFrequencies is the value list of the body enum BillRepeatFrequency, sorted by name as the CLI prints it.
const billRepeatFrequencies = "half-year, monthly, quarterly, weekly, yearly"

// billSuite holds the tests of the bills and the subscriptions group. Both groups have the same eight operations on
// the same objects, with the bodies BillStore and BillUpdate; the server answers both with objects of type bills.
// Bills belong to the owner, whom all suites share, so every test works on bills it created itself with a unique
// name, books only on its own asset accounts, and uses dates of its own year: 2028 for bills, 2029 for
// subscriptions, a different month per test.
type billSuite struct {
	groupSuite

	// group is the command group and the API path segment: bills or subscriptions.
	group string
	// year is the year of the dates of the group's tests.
	year string
}

// date returns the date year-monthDay of the group's year, monthDay as MM-DD.
func (s *billSuite) date(monthDay string) string {
	return s.year + "-" + monthDay
}

// dateTime returns [billSuite.date] as the date-time of the spec type of the bill dates, at midnight UTC.
func (s *billSuite) dateTime(monthDay string) string {
	return s.date(monthDay) + "T00:00:00+00:00"
}

// store creates a bill due monthly from the day monthDay of the group's year through the group's API endpoint and
// returns its id and name.
func (s *billSuite) store(f *firefly, monthDay string) (string, string) {
	s.T().Helper()

	return s.storeBill(f, s.group, s.date(monthDay))
}

// bill returns the attributes of the bill id on f, read through the group's API endpoint, or nil if it does not exist.
func (s *billSuite) bill(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/"+s.group+"/"+id)
	if data == nil {
		return nil
	}

	return s.field(data, "attributes")
}

// billNames returns the names of all bills on f, read through the group's API endpoint.
func (s *billSuite) billNames(f *firefly) []string {
	s.T().Helper()

	bills := s.apiAll(f, "/v1/"+s.group, nil)
	names := make([]string, 0, len(bills))
	for _, bill := range bills {
		names = append(names, s.str(bill, "attributes", "name"))
	}

	return names
}

// storePayment books a withdrawal of amount on date (YYYY-MM-DD) linked to the bill id on an own asset account of f
// through the API and returns the transaction group id.
func (s *billSuite) storePayment(f *firefly, id, date, amount string) string {
	s.T().Helper()

	body := withdrawal(s.storeAccount(f), "e2e bill payment "+randomSuffix(), date, amount)
	group, _ := s.storeTransaction(f, s.withSplit(body, map[string]any{"bill_id": id}))

	return group
}

// cliBill returns the body of [bill] for the CLI, named name and due from January 5 of the group's year, with the date
// written as the date-time of the spec.
func (s *billSuite) cliBill(name string) map[string]any {
	return bill(name, s.dateTime("01-05"))
}

func (s *billSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		name := newBillName()
		groupTitle := "e2e object group " + randomSuffix()
		body := s.cliBill(name)
		body["object_group_title"] = groupTitle

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, s.group, "store"))

		s.Equal("bills", s.str(stored, "data", "type"))
		s.Equal(name, s.str(stored, "data", "attributes", "name"))
		s.Equal("monthly", s.str(stored, "data", "attributes", "repeat_freq"))
		s.equalDecimal("10", s.str(stored, "data", "attributes", "amount_min"))
		s.equalDecimal("20", s.str(stored, "data", "attributes", "amount_max"))
		s.Equal(groupTitle, s.str(stored, "data", "attributes", "object_group_title"))
		s.Equal(name, s.str(s.bill(shared, s.str(stored, "data", "id")), "name"), "the bill must exist")
	})

	s.Run("store rejects an unknown body field with exit code 2 and sends nothing", func() {
		name := newBillName()
		body := s.cliBill(name)
		body["paid_dates"] = []any{}

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, s.group, "store")

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: paid_dates")
		s.NotContains(s.billNames(shared), name, "the bill must not exist")
	})

	s.Run("store rejects a field of the wrong JSON type with exit code 2 and sends nothing", func() {
		name := newBillName()
		body := s.cliBill(name)
		body["skip"] = "1"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, s.group, "store")

		s.requireUsage(res, "error: usage error: -: invalid request: skip: expected number, got string")
		s.NotContains(s.billNames(shared), name, "the bill must not exist")
	})

	s.Run("store rejects a repeat frequency outside the enum with exit code 2 and sends nothing", func() {
		name := newBillName()
		body := s.cliBill(name)
		body["repeat_freq"] = "fortnightly"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, s.group, "store")

		s.requireUsage(res, `error: usage error: -: invalid request: repeat_freq: invalid value "fortnightly", `+
			"expected one of "+billRepeatFrequencies)
		s.NotContains(s.billNames(shared), name, "the bill must not exist")
	})

	s.Run("a bill without maximum amount is rejected with one line per field, sorted", func() {
		body := s.cliBill(newBillName())
		delete(body, "amount_max")

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, s.group, "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The maximum amount field is required\. `+
			`\(and 1 more error\)\n`+
			`  amount_max: The maximum amount field is required\.\n`+
			`  amount_min: The minimum amount cannot be larger than the maximum amount\.$`)
	})

	s.Run("a taken name is rejected with the field message", func() {
		_, name := s.store(shared, "01-05")

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(s.cliBill(name))}, s.group, "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: This name is already in use\.\n`+
			`  name: This name is already in use\.$`)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		names := []string{newBillName(), newBillName(), newBillName()}
		invalid := s.cliBill(names[1])
		invalid["bogus"] = 1
		stdin := `{"body":` + s.jsonBody(s.cliBill(names[0])) + "}\n" +
			`{"body":` + s.jsonBody(invalid) + "}\n" +
			`{"body":` + s.jsonBody(s.cliBill(names[2])) + "}\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, s.group, "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Equal(names[i], s.str(s.decodeJSON(lines[i].Body), "data", "attributes", "name"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		stored := s.billNames(shared)
		s.Contains(stored, names[0])
		s.NotContains(stored, names[1], "the bill of the invalid line must not exist")
		s.Contains(stored, names[2])
	})
}

func (s *billSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the bill by id", func() {
		id, name := s.store(shared, "02-05")

		got := s.requireJSON(s.run(shared, s.group, "get", id))

		s.Equal("bills", s.str(got, "data", "type"))
		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(name, s.str(got, "data", "attributes", "name"))
	})

	// The pay dates are those of the range after the last payment in it.
	s.Run("get --start --end lists the pay dates still open and the payments of the range", func() {
		id, _ := s.store(shared, "02-05")
		group := s.storePayment(shared, id, s.date("02-05"), "15")

		got := s.requireJSON(s.run(shared, s.group, "get", "--start", s.date("02-01"), "--end", s.date("03-31"), id))

		s.Equal([]any{s.dateTime("03-05")}, s.items(got, "data", "attributes", "pay_dates"))
		paid := s.items(got, "data", "attributes", "paid_dates")
		s.Require().Len(paid, 1)
		s.Equal(group, s.str(paid[0], "transaction_group_id"))
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, s.group, "get", unknownID))
	})

	s.Run("get without the id is a usage error", func() {
		s.requireUsage(s.run(shared, s.group, "get"),
			"error: usage error: "+s.group+" get: missing argument <id>, see 'ff3 help "+s.group+" get'")
	})
}

func (s *billSuite) TestList() {
	shared := s.env.shared
	id, _ := s.store(shared, "04-05")

	s.Run("list contains the own bill", func() {
		s.Contains(s.ids(s.allPages(shared, s.group, "list")), id)
	})

	// The range does not select the bills but the payments shown with them.
	s.Run("list --start --end contains the own bill with its payments of the range", func() {
		group := s.storePayment(shared, id, s.date("04-05"), "12")
		// payments returns the transactions that paid the own bill in the list of the month.
		payments := func(month string) []string {
			paid := []string{}
			for _, item := range s.allPages(shared, s.group, "list", "--start", s.date(month+"-01"), "--end",
				s.date(month+"-28")) {
				if s.str(item, "id") != id {
					continue
				}
				for _, date := range s.items(item, "attributes", "paid_dates") {
					paid = append(paid, s.str(date, "transaction_group_id"))
				}
			}

			return paid
		}

		s.Equal([]string{group}, payments("04"))
		s.Empty(payments("06"))
	})

	s.Run("list --limit 1 --page 2 prints the second object", func() {
		for range 2 {
			s.store(shared, "04-05")
		}

		s.requireSecondPage(shared, s.group)
	})
}

func (s *billSuite) TestListAttachment() {
	shared := s.env.shared

	s.Run("list-attachment contains the attachment of the own bill", func() {
		id, _ := s.store(shared, "05-05")
		attachment := s.storeAttachment(shared, "Bill", id)

		s.Contains(s.ids(s.allPages(shared, s.group, "list-attachment", id)), attachment)
	})

	s.Run("list-attachment of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, s.group, "list-attachment", unknownID))
	})
}

func (s *billSuite) TestListRule() {
	shared := s.env.shared

	s.Run("list-rule contains the rule that links to the own bill", func() {
		id, name := s.store(shared, "06-05")
		rule := s.storeBillRule(shared, name)

		s.Contains(s.ids(s.allPages(shared, s.group, "list-rule", id)), rule)
	})

	// The overlay adds the paging flags (docs/firefly-iii-api.md, "Query parameters"). The own bill has only the own
	// rules.
	s.Run("list-rule --page --limit pages through the rules of the own bill", func() {
		id, name := s.store(shared, "06-05")
		rules := []string{s.storeBillRule(shared, name), s.storeBillRule(shared, name), s.storeBillRule(shared, name)}

		s.requirePaged(rules, func(page string) any {
			return s.requireJSON(s.run(shared, s.group, "list-rule", "--page", page, "--limit", "1", id))
		})
	})

	s.Run("list-rule of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, s.group, "list-rule", unknownID))
	})
}

func (s *billSuite) TestListTransaction() {
	shared := s.env.shared
	id, _ := s.store(shared, "07-05")
	group := s.storePayment(shared, id, s.date("07-05"), "12")

	s.Run("list-transaction contains the payment of the own bill", func() {
		s.Contains(s.ids(s.allPages(shared, s.group, "list-transaction", id)), group)
	})

	s.Run("list-transaction filters by date range", func() {
		in := s.allPages(shared, s.group, "list-transaction", "--start", s.date("07-01"), "--end", s.date("07-31"), id)
		s.Contains(s.ids(in), group)

		out := s.allPages(shared, s.group, "list-transaction", "--start", s.date("08-01"), "--end", s.date("08-31"), id)
		s.NotContains(s.ids(out), group)
	})

	// The spec calls the parameter type, which 6.7.23 ignores silently; the overlay renames it to types
	// (docs/firefly-iii-api.md, "Query parameters"). The server links only withdrawals to a bill, so a list of another
	// type must be empty.
	s.Run("list-transaction --types lists only the transactions of the type", func() {
		s.Equal([]string{group}, s.ids(s.allPages(shared, s.group, "list-transaction", "--types", "withdrawal", id)))
		s.Empty(s.allPages(shared, s.group, "list-transaction", "--types", "deposit", id))
	})

	s.Run("list-transaction with a type outside the enum is a usage error", func() {
		s.requireFailure(s.run(shared, s.group, "list-transaction", "--types", "bogus", id), 2,
			`(?m)^error: usage error: `+s.group+` list-transaction: --types: invalid value "bogus", expected one of all, `)
	})

	s.Run("list-transaction of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, s.group, "list-transaction", unknownID))
	})
}

func (s *billSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and the change is visible", func() {
		id, _ := s.store(shared, "09-05")
		name := newBillName()

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: `{"name":"` + name + `","amount_max":"25"}`},
			s.group, "update", id))

		s.Equal(name, s.str(updated, "data", "attributes", "name"))
		s.Equal(name, s.str(s.bill(shared, id), "name"))
		s.equalDecimal("25", s.str(s.bill(shared, id), "amount_max"))
	})

	s.Run("update of a get response needs stripping to the update schema", func() {
		id, name := s.store(shared, "09-05")
		got := s.requireJSON(s.run(shared, s.group, "get", id))
		attributes, ok := s.field(got, "data", "attributes").(map[string]any)
		s.Require().True(ok)
		attributes["name"] = newBillName()

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, s.group, "update", id)

		unknown := s.unknownFields(attributes, billUpdateFields())
		s.Contains(unknown, "created_at")
		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: "+unknown)
		s.Equal(name, s.str(s.bill(shared, id), "name"), "the bill must be unchanged")

		stripped := s.withoutNulls(attributes, billUpdateFields())
		res = s.runWith(shared, cliInput{stdin: s.jsonBody(stripped)}, s.group, "update", id)

		s.Equal(attributes["name"], s.str(s.requireJSON(res), "data", "attributes", "name"))
		s.Equal(attributes["name"], s.str(s.bill(shared, id), "name"))
	})

	s.Run("help lists the path argument, the flags and the body fields that update accepts", func() {
		s.requireOperationHelp(s.run(shared, "help", s.group, "update"), operationHelp{
			usage: "Usage: ff3 [global flags] " + s.group + " update [flags] <id> [input...]",
			args:  []string{"<id>"},
			flags: []helpFlag{batchFlag()},
			body: []string{
				"active", "amount_max", "amount_min", "currency_code", "currency_id", "date", "end_date",
				"extension_date", "name", "notes", "object_group_id", "object_group_title", "repeat_freq", "skip",
			},
		})
	})

	s.Run("update to a taken name is rejected with the field message", func() {
		_, taken := s.store(shared, "09-05")
		id, _ := s.store(shared, "09-05")

		res := s.runWith(shared, cliInput{stdin: `{"name":"` + taken + `"}`}, s.group, "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: This name is already in use\.\n`+
			`  name: This name is already in use\.$`)
	})

	s.Run("update of an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"name":"` + newBillName() + `"}`}, s.group, "update", unknownID)

		s.requireNotFound(res)
	})
}

// storeGrouped creates a bill in a new object group through the group's API endpoint and returns the id of the bill and
// the id of the object group.
func (s *billSuite) storeGrouped(f *firefly) (string, string) {
	s.T().Helper()

	body := bill(newBillName(), s.date("09-05"))
	body["object_group_title"] = "e2e object group " + randomSuffix()
	stored := s.apiStore(f, "/v1/"+s.group, s.jsonBody(body))

	return s.str(stored, "id"), s.str(stored, "attributes", "object_group_id")
}

// TestObjectGroupIDs covers object_group_id, which Firefly III does not check: it cuts any text to a number, and with
// 0 it removes the bill from its object group.
func (s *billSuite) TestObjectGroupIDs() {
	shared := s.env.shared

	s.Run("store refuses an invalid object group and sends nothing", func() {
		_, group := s.storeGrouped(shared)
		for _, value := range []string{group + "abc", "abc"} {
			name := newBillName()
			body := s.cliBill(name)
			body["object_group_id"] = value

			res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, s.group, "store")

			s.requireInvalidID(res, "object_group_id", value)
			s.NotContains(s.billNames(shared), name, "the bill must not exist")
		}
	})

	s.Run("update refuses an invalid object group and changes nothing", func() {
		id, _ := s.storeGrouped(shared)
		_, other := s.storeGrouped(shared)
		before := s.bill(shared, id)
		for _, value := range []string{other + "e0", "abc"} {
			res := s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]any{"object_group_id": value})}, s.group,
				"update", id)

			s.requireInvalidID(res, "object_group_id", value)
			s.Equal(before, s.bill(shared, id), "the bill must be unchanged")
		}
	})

	for _, test := range []removal{
		{"object_group_id", ""},
		{"object_group_id", nil},
		{"object_group_id", "0"},
		{"object_group_title", ""},
		{"object_group_title", nil},
	} {
		s.Run("update removes the object group: "+test.name(), func() {
			id, group := s.storeGrouped(shared)
			s.Require().Equal(group, s.str(s.bill(shared, id), "object_group_id"))

			s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]any{test.field: test.value})}, s.group,
				"update", id))

			s.Nil(s.field(s.bill(shared, id), "object_group_id"))
		})

		s.Run("store without an object group: "+test.name(), func() {
			body := s.cliBill(newBillName())
			body[test.field] = test.value

			stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, s.group, "store"))

			s.Nil(s.field(s.bill(shared, s.str(stored, "data", "id")), "object_group_id"))
		})
	}

	s.Run("update takes the object group ID of a get response", func() {
		id, _ := s.storeGrouped(shared)
		target, _ := s.store(shared, "09-05")
		group := s.field(s.requireJSON(s.run(shared, s.group, "get", id)), "data", "attributes", "object_group_id")

		s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(map[string]any{"object_group_id": group})}, s.group,
			"update", target))

		s.Equal(group, s.field(s.bill(shared, target), "object_group_id"))
	})
}

func (s *billSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own bill and prints nothing", func() {
		id, _ := s.store(shared, "10-05")

		res := s.run(shared, s.group, "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.bill(shared, id), "the bill must be deleted")
	})

	s.Run("delete of an unknown id is not found", func() {
		s.requireNotFound(s.run(shared, s.group, "delete", unknownID))
	})
}

func (s *billSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help lists the verbs of the group", func() {
		res := s.run(shared, "help", s.group)

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{
			"delete", "get", "list", "list-attachment", "list-rule", "list-transaction", "store", "update",
		} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, s.group, "frob"),
			`error: usage error: unknown command "`+s.group+` frob", see 'ff3 help `+s.group+`'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, s.group),
			"error: usage error: no command given, see 'ff3 help "+s.group+"'")
	})

	s.Run("flags after the id do the same as before it", func() {
		id, _ := s.store(shared, "11-05")
		start, end := s.date("11-01"), s.date("11-30")

		before := s.requireJSON(s.run(shared, s.group, "get", "--start", start, "--end", end, id))
		after := s.requireJSON(s.run(shared, s.group, "get", id, "--start", start, "--end", end))

		s.NotEmpty(s.items(after, "data", "attributes", "pay_dates"), "the bill is due in the period")
		s.Equal(before, after)
	})
}

// BillsSuite covers the bills group with the tests of [billSuite].
type BillsSuite struct {
	billSuite
}

// newBillsSuite returns the suite of the bills group on env.
func newBillsSuite(env *fireflyEnv) *BillsSuite {
	return &BillsSuite{billSuite{env: env, group: "bills", year: "2028"}}
}
