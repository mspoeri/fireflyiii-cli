//go:build e2e

package e2e_test

import (
	"strconv"
	"strings"
)

// BookingsSuite follows a transaction: it is stored in every way that ff3 takes an input, changed, and gets an
// attachment.
type BookingsSuite struct {
	groupSuite
}

func (s *BookingsSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		account := s.storeAccount(shared)
		description := "e2e store " + randomSuffix()
		body := s.jsonBody(withdrawal(account, description, "2026-05-03", "12.34"))

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "transactions", "store"))

		s.Equal("transactions", s.str(stored, "data", "type"))
		split := s.firstSplit(stored)
		s.Equal(description, s.str(split, "description"))
		s.Equal("withdrawal", s.str(split, "type"))
		s.Equal(account, s.str(split, "source_id"))
		s.equalDecimal("12.34", s.str(split, "amount"))
		s.NotNil(s.transaction(shared, s.str(stored, "data", "id")), "the transaction must exist")
	})

	s.Run("store sends one request per input in order, files and - for stdin", func() {
		account := s.storeAccount(shared)
		descriptions := []string{"e2e first " + randomSuffix(), "e2e piped " + randomSuffix(), "e2e last " + randomSuffix()}
		in := cliInput{
			stdin: s.jsonBody(withdrawal(account, descriptions[1], "2026-05-03", "2")),
			files: map[string]string{
				"first.json": s.jsonBody(withdrawal(account, descriptions[0], "2026-05-03", "1")),
				"last.json":  s.jsonBody(withdrawal(account, descriptions[2], "2026-05-03", "3")),
			},
		}

		res := s.runWith(shared, in, "transactions", "store", s.inputPath("first.json"), "-", s.inputPath("last.json"))

		stored := s.requireJSONStream(res)
		s.Require().Len(stored, 3, res.stdout)
		for i, description := range descriptions {
			s.Equal(description, s.str(s.firstSplit(stored[i]), "description"))
		}
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		account := s.storeAccount(shared)
		descriptions := []string{"e2e batch " + randomSuffix(), "e2e batch " + randomSuffix(), "e2e batch " + randomSuffix()}
		var stdin strings.Builder
		for i, description := range descriptions {
			body := withdrawal(account, description, "2026-05-03", strconv.Itoa(i+1))
			if i == 1 {
				s.bodySplit(body)["bogus"] = true
			}
			stdin.WriteString(s.jsonBody(map[string]any{"body": body}) + "\n")
		}

		res := s.runWith(shared, cliInput{stdin: stdin.String()}, "transactions", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Equal(descriptions[i], s.str(s.firstSplit(s.decodeJSON(lines[i].Body)), "description"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: transactions[0].bogus", lines[1].Error)
		booked := s.accountDescriptions(shared, account)
		s.Contains(booked, descriptions[0])
		s.NotContains(booked, descriptions[1], "the transaction of the invalid line must not exist")
		s.Contains(booked, descriptions[2])
	})
}

func (s *BookingsSuite) TestUpdateIDs() {
	shared := s.env.shared

	// The flow of docs/scripting.md, get | jq | update, with every ID as get returns it, also null.
	s.Run("update takes the IDs of a get response", func() {
		group, _ := s.storeSplits(shared)
		before := s.items(s.requireJSON(s.run(shared, "transactions", "get", group)), "data", "attributes", "transactions")
		fields := []string{
			"transaction_journal_id", "source_id", "destination_id", "currency_id", "foreign_currency_id", "budget_id",
			"category_id", "bill_id",
		}
		splits := make([]any, 0, len(before))
		for _, split := range before {
			ids := map[string]any{"description": "e2e changed"}
			for _, field := range fields {
				ids[field] = s.field(split, field)
			}
			splits = append(splits, ids)
		}
		body := s.jsonBody(map[string]any{"group_title": "e2e changed", "transactions": splits})

		s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "transactions", "update", group))

		after := s.items(s.transaction(shared, group), "transactions")
		s.Require().Len(after, len(before))
		for i, split := range after {
			s.Equal("e2e changed", s.str(split, "description"))
			for _, field := range fields {
				s.Equal(s.field(before[i], field), s.field(split, field), field)
			}
		}
	})
}

func (s *BookingsSuite) TestRewrite() {
	s.Run("get | jq | update changes one split of a transaction and keeps the others", func() {
		id, want, journal := s.storeThreeSplits()

		s.rewrite("transactions", id, jqBody+`.transactions |= map(if .transaction_journal_id == "`+journal+
			`" then .description = "Rent" else . end)`)

		changed, ok := want[journal].(map[string]any)
		s.Require().True(ok)
		changed["description"] = "Rent"
		after := s.attributes("transactions", id)
		s.Equal("e2e splits", s.str(after, "group_title"))
		s.Equal(want, s.splits(id))
	})
}

func (s *BookingsSuite) TestAttachment() {
	shared := s.env.shared

	s.Run("an attachment of the journal of an own split is stored, uploaded and downloaded", func() {
		_, journal := s.storeTransaction(shared,
			withdrawal(s.storeAccount(shared), "e2e attached "+randomSuffix(), "2026-05-03", "1"))
		body := s.jsonBody(map[string]string{
			"filename":        "e2e-" + randomSuffix() + ".bin",
			"attachable_type": "TransactionJournal",
			"attachable_id":   journal,
		})

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "attachments", "store"))

		s.Equal("TransactionJournal", s.str(stored, "data", "attributes", "attachable_type"))
		s.Equal(journal, s.str(stored, "data", "attributes", "attachable_id"))
		s.requireRoundTrip(shared, s.str(stored, "data", "id"), s.binaryPayload())
	})
}
