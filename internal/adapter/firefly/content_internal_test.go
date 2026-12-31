//go:build unit

package firefly

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// ContentSuite sends bodies through [API.Validate], so that they pass the check of their types too.
type ContentSuite struct {
	suite.Suite

	api *API
}

func TestContent(t *testing.T) {
	suite.Run(t, new(ContentSuite))
}

func (s *ContentSuite) SetupTest() {
	s.api = &API{table: client.Bindings()}
}

// check requires that the operation refuses the body for the reason want, or accepts it if want is empty.
func (s *ContentSuite) check(operationID string, args []string, body, want string) {
	s.T().Helper()

	err := s.api.Validate(port.FireflyRequest{OperationID: operationID, Args: args, JSON: []byte(body)})
	if want == "" {
		s.Require().NoError(err, body)

		return
	}

	s.Require().ErrorIs(err, port.ErrInvalidRequest, body)
	s.Equal("invalid request: "+want, fullText(err), body)
}

func (s *ContentSuite) TestLocation() {
	const refused = "a location needs latitude, longitude and zoom_level; send all three or none of them"
	for fields, want := range map[string]struct{ store, update bool }{
		`"description":"x"`: {true, true},
		`"latitude":52.5,"longitude":13.25,"zoom_level":10`:   {true, true},
		`"latitude":0,"longitude":0,"zoom_level":0`:           {true, true},
		`"latitude":null,"longitude":null,"zoom_level":null`:  {true, true},
		`"latitude":52.5,"longitude":13.25,"zoom_level":null`: {false, true},
		`"latitude":null,"longitude":13.25,"zoom_level":10`:   {false, false},
		`"latitude":52.5,"longitude":null,"zoom_level":10`:    {false, false},
		`"latitude":null,"longitude":null,"zoom_level":10`:    {false, false},
		`"latitude":52.5,"longitude":null,"zoom_level":null`:  {false, false},
		`"latitude":52.5,"longitude":13.25`:                   {false, false},
		`"longitude":13.25,"zoom_level":10`:                   {false, false},
		`"zoom_level":10`:                                     {false, false},
		`"latitude":null`:                                     {true, false},
		`"latitude":null,"longitude":null`:                    {true, false},
	} {
		body := `{"transactions":[{},{` + fields + `}]}`
		zero := `{"transactions":[{},{"transaction_journal_id":"0",` + fields + `}]}`
		changed := `{"transactions":[{},{"transaction_journal_id":"1",` + fields + `}]}`
		reason := func(accepted bool) string {
			if accepted {
				return ""
			}

			return "transactions[1]: " + refused
		}

		s.check("storeTransaction", nil, body, reason(want.store))
		s.check("updateTransaction", []string{"1"}, body, reason(want.store)) // it adds the split
		s.check("updateTransaction", []string{"1"}, zero, reason(want.store)) // so does this one
		s.check("updateTransaction", []string{"1"}, changed, reason(want.update))
	}

	// A single split without an ID, or with the ID 0, can be the one that the transaction has.
	for _, id := range []string{``, `"transaction_journal_id":"0",`} {
		single := `{"transactions":[{` + id
		s.check("updateTransaction", []string{"1"}, single+`"latitude":1,"longitude":2,"zoom_level":null}]}`, "")
		s.check("updateTransaction", []string{"1"}, single+`"latitude":null}]}`, "transactions[0]: "+refused)
	}

	for _, body := range []string{`{}`, `{"transactions":null}`, `{"transactions":[]}`, `{"transactions":[null]}`} {
		s.check("storeTransaction", nil, body, "")
		s.check("updateTransaction", []string{"1"}, body, "")
	}
	// Other objects have their own rules.
	s.check("updateAccount", []string{"1"}, `{"latitude":null}`, "")
	s.check("storeTag", nil, `{"tag":"x","latitude":52.5}`, "")
}

func (s *ContentSuite) TestPreferenceData() {
	for _, data := range []string{
		`null`, `""`, `" "`, `"\t\r\n"`, `"\u00a0"`, `"\u200e"`, "\"\u200b \u2060\"", ` null `,
	} {
		s.check("storePreference", nil, `{"name":"x","data":`+data+`}`,
			"data: empty value; send a value, because Firefly III stores none and can delete the preference")
	}
	for _, data := range []string{
		`false`, `true`, `0`, `"0"`, `"x"`, `" x "`, `[]`, `[""]`, `["a",1]`, `{}`, `{"a":null}`, `"null"`, `"\u0001"`,
	} {
		s.check("storePreference", nil, `{"name":"x","data":`+data+`}`, "")
	}
	// The server refuses these itself, and the preference stays.
	for _, data := range []string{`null`, `""`} {
		s.check("updatePreference", []string{"x"}, `{"data":`+data+`}`, "")
	}
}

func (s *ContentSuite) TestFailingSearch() {
	validate := func(operationID, query string) error {
		return s.api.Validate(port.FireflyRequest{
			OperationID: operationID, Query: map[string][]string{"query": {query}, "field": {"all"}},
		})
	}
	search := func(query string) error {
		return s.api.Validate(port.FireflyRequest{
			OperationID: opSearchTransactions, Query: map[string][]string{"query": {query}},
		})
	}

	s.Require().ErrorIs(search("type:x created_on:2026-01-31"), port.ErrInvalidRequest)
	s.Equal(`invalid request: query query: Firefly III fails on the operator "created_on"; use created_at_on`,
		fullText(search("type:x created_on:2026-01-31")))
	s.Require().NoError(search("type:x created_at_on:2026-01-31"))
	s.Require().NoError(validate("searchAccounts", "created_on:2026-01-31"), "text without operators")
}

func (s *ContentSuite) TestRuleValues() {
	const (
		action  = `value is missing, and Firefly III fails without it; send "value": "" if the action needs none`
		trigger = `value is missing, and Firefly III fails without it; send "value": "true" if the trigger needs none`
	)
	update := []string{"1"}

	body := `{"actions":[{"type":"set_category","value":"x"},{"type":"clear_category"}]}`
	s.check("storeRule", nil, body, "actions[1]: "+action)
	s.check("updateRule", update, body, "actions[1]: "+action)
	// The server reports the missing value of the other types, and a missing type.
	for _, item := range []string{
		`{"type":"clear_category","value":""}`, `{"type":"clear_category","value":null}`, `{"type":"set_category"}`, `{}`,
	} {
		s.check("storeRule", nil, `{"actions":[`+item+`]}`, "")
		s.check("updateRule", update, `{"actions":[`+item+`]}`, "")
	}

	body = `{"triggers":[{"type":"has_no_category","value":"true"},{"type":"has_no_category"}]}`
	s.check("storeRule", nil, body, "")
	s.check("updateRule", update, body, "triggers[1]: "+trigger)
	for _, triggers := range []string{`[{"type":"has_no_category","value":null}]`, `[{}]`, `[]`, `null`} {
		s.check("updateRule", update, `{"triggers":`+triggers+`}`, "")
	}
}

func (s *ContentSuite) TestUncheckedActions() {
	types := strings.Fields(uncheckedActions)

	s.Len(types, 7)
	s.True(slices.IsSorted(types), "sorted, so that a new name has one place")
	for _, kind := range types {
		s.check("storeRule", nil, `{"actions":[{"type":"`+kind+`","value":""}]}`, "") // the enum has the type
		s.Require().Error(s.api.Validate(port.FireflyRequest{
			OperationID: "storeRule", JSON: []byte(`{"actions":[{"type":"` + kind + `"}]}`),
		}), kind)
	}
}

func (s *ContentSuite) TestUselessOperations() {
	s.check("listExchangeRatesByCurrency", []string{"EUR"}, "", "Firefly III has no code for it")

	err := s.api.Validate(port.FireflyRequest{
		OperationID: "validateActionExpression", Query: map[string][]string{"expression": {"=x"}},
	})
	s.Require().EqualError(err, "invalid request: Firefly III calls every expression valid")
}

func (s *ContentSuite) TestNoObjectGroup() {
	const refused = `object_group_id: Firefly III ignores 0; send "object_group_title": "" to take the piggy bank out ` +
		"of its group"
	for body, want := range map[string]string{
		`{"object_group_id":"0"}`:                           refused,
		`{"object_group_id":"00","name":"x"}`:               refused,
		`{"object_group_id":"10"}`:                          "",
		`{"object_group_id":"0","object_group_title":"x"}`:  "",
		`{"object_group_id":"0","object_group_title":""}`:   "",
		`{"object_group_id":"0","object_group_title":null}`: "",
		// The server refuses these itself.
		`{"object_group_id":""}`:   "",
		`{"object_group_id":null}`: "",
	} {
		s.check("updatePiggyBank", []string{"1"}, body, want)
	}
}

func (s *ContentSuite) TestIgnoredGroupTitle() {
	const refused = "object_group_title: Firefly III ignores it next to the object_group_id 0; send only one of the two"
	const both = `{"object_group_id":"0","object_group_title":"x"}`
	for body, want := range map[string]string{
		both: refused,
		`{"object_group_id":"00","object_group_title":"x"}`: refused,
		`{"object_group_id":"0","object_group_title":""}`:   "",
		`{"object_group_id":"0","object_group_title":" "}`:  "",
		`{"object_group_id":"0","object_group_title":null}`: "",
		`{"object_group_id":"0"}`:                           "",
		`{"object_group_id":"1","object_group_title":"x"}`:  "",
		`{"object_group_title":"x"}`:                        "",
	} {
		s.check(updateAccountOperation, []string{"1"}, body, want)
	}
	s.check("storeAccount", nil, `{"name":"a","type":"asset","object_group_id":"0","object_group_title":"x"}`, "")
	s.check("updateBill", []string{"1"}, both, "")
	s.check("updateSubscription", []string{"1"}, both, "")
	s.check("updatePiggyBank", []string{"1"}, both, "")
}

func (s *ContentSuite) TestMovedAttachment() {
	const refused = "attachable_id is missing; without it Firefly III ignores attachable_type"
	for body, want := range map[string]string{
		`{"attachable_type":"Budget"}`:                     refused,
		`{"attachable_type":"Budget","title":"x"}`:         refused,
		`{"attachable_type":"Budget","attachable_id":"1"}`: "",
		`{"title":"x"}`: "",
		// The server refuses these itself.
		`{"attachable_id":"1"}`:                             "",
		`{"attachable_type":null}`:                          "",
		`{"attachable_type":"Budget","attachable_id":null}`: "",
		`{"attachable_type":"Budget","attachable_id":""}`:   "",
	} {
		s.check("updateAttachment", []string{"1"}, body, want)
	}
	s.check("storeAttachment", nil, `{"attachable_type":"Budget"}`, "")
}
