//go:build unit

package firefly

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// portMethod is a call of a method of the port, with everything that it is expected to send.
type portMethod struct {
	call func(ctx context.Context, a *API) error
	// answers are the bodies of the answers, one for each request.
	answers []string
	// reads are the operations of the requests, in their order. None of them may change anything.
	reads []string
	// changes is the only operation of a method that changes something, and empty for a method that reads.
	changes string
}

func portMethods() map[string]portMethod {
	return map[string]portMethod{
		"Operations": {call: func(_ context.Context, a *API) error {
			a.Operations()

			return nil
		}},
		"Check": {call: func(_ context.Context, a *API) error { return a.Check() }},
		"Validate": {call: func(_ context.Context, a *API) error {
			return a.Validate(port.FireflyRequest{OperationID: "deleteAccount", Args: []string{"1"}})
		}},
		"Call": {
			call: func(ctx context.Context, a *API) error {
				result, err := a.Call(ctx, port.FireflyRequest{OperationID: "enableCurrency", Args: []string{"EUR"}})
				if err != nil {
					return err
				}

				return result.Body.Close()
			},
			answers: []string{`{}`}, changes: "enableCurrency",
		},
		"Loss": {
			call: func(ctx context.Context, a *API) error {
				_, err := a.Loss(ctx, port.FireflyRequest{
					OperationID: "updateTag", Args: []string{"food"}, JSON: []byte(`{"description":"a"}`),
				})

				return err
			},
			answers: []string{`{"data":{"attributes":{}}}`}, reads: []string{"getTag"},
		},
		"CallAll": {
			call: func(ctx context.Context, a *API) error {
				_, err := a.CallAll(ctx, port.FireflyRequest{OperationID: "listAccount"})

				return err
			},
			answers: []string{pageOf(1, 2, 2, account("1")), pageOf(2, 2, 2, account("2"))},
			reads:   []string{"listAccount", "listAccount"},
		},
		"Splits": {
			call: func(ctx context.Context, a *API) error {
				_, err := a.Splits(ctx, "12")

				return err
			},
			answers: []string{single("14")}, reads: []string{"getTransaction"},
		},
		"LinkTypes": {
			call: func(ctx context.Context, a *API) error {
				_, err := a.LinkTypes(ctx)

				return err
			},
			answers: []string{pageOf(1, 1, 0)}, reads: []string{"listLinkType"},
		},
		"Links": {
			call: func(ctx context.Context, a *API) error {
				_, err := a.Links(ctx, "14")

				return err
			},
			answers: []string{pageOf(1, 1, 0)}, reads: []string{"listLinksByJournal"},
		},
		"StoreLink": {
			call: func(ctx context.Context, a *API) error {
				_, err := a.StoreLink(ctx, port.Link{TypeID: "4", From: "14", To: "8"})

				return err
			},
			answers: []string{`{"data":{"id":"31"}}`}, changes: "storeTransactionLink",
		},
		"Names": {
			call: func(ctx context.Context, a *API) error {
				_, err := a.Names(ctx, port.TextTag)
				if err != nil {
					return err
				}
				_, err = a.Names(ctx, port.TextCategory)

				return err
			},
			answers: []string{pageOf(1, 1, 0), pageOf(1, 1, 0)}, reads: []string{"listTag", "listCategory"},
		},
		"SearchTransactions": {
			call: func(ctx context.Context, a *API) error {
				_, err := a.SearchTransactions(ctx, "q")

				return err
			},
			answers: []string{pageOf(1, 1, 0)}, reads: []string{"searchTransactions"},
		},
		"Transaction": {
			call: func(ctx context.Context, a *API) error {
				_, err := a.Transaction(ctx, "2")

				return err
			},
			answers: []string{dataOf(group("2", `null`, plain("21")))}, reads: []string{"getTransaction"},
		},
		"UpdateTransaction": {
			call: func(ctx context.Context, a *API) error {
				_, err := a.UpdateTransaction(ctx, &port.Transaction{ID: "2"}, nil)

				return err
			},
			answers: []string{dataOf(group("2", `null`, plain("21")))}, changes: "updateTransaction",
		},
		"StoredText": {call: func(_ context.Context, a *API) error {
			a.StoredText(port.TextTag, "a")

			return nil
		}},
		"MaxLength": {call: func(_ context.Context, a *API) error {
			a.MaxLength(port.TextTag)

			return nil
		}},
		"CheckQuery": {call: func(_ context.Context, a *API) error { return a.CheckQuery("type:x") }},
		"ExtentOf": {call: func(_ context.Context, a *API) error {
			a.ExtentOf([]byte(pageOf(1, 1, 0)))

			return nil
		}},
	}
}

// noted returns the generated table. Each call of an operation adds its ID to calls.
func noted(calls *[]string) map[string]func() client.Binding {
	table := map[string]func() client.Binding{}
	for id, create := range client.Bindings() {
		table[id] = func() client.Binding {
			b := create()
			send := b.Call
			b.Call = func(ctx context.Context, c *client.Client, contentType string, body io.Reader) (*http.Response, error) {
				*calls = append(*calls, id)

				return send(ctx, c, contentType, body)
			}

			return b
		}
	}

	return table
}

type RequestsSuite struct {
	suite.Suite
}

// TestEveryMethod calls every method of the port. The read-only mode of the domain relies on the methods that read to
// change nothing, and nothing may be sent without [API.send].
func (s *RequestsSuite) TestEveryMethod() {
	operations := client.Bindings()
	methods := portMethods()
	api := reflect.TypeFor[port.FireflyAPI]()
	s.Len(methods, api.NumMethod())
	for portMethod := range api.Methods() {
		name := portMethod.Name
		s.Run(name, func() {
			method, ok := methods[name]
			s.Require().True(ok, "a new method of the port needs an entry in portMethods")
			var calls []string
			server := answers(method.answers...)
			a := newAPI(slog.New(slog.DiscardHandler), Options{URL: testURL, Token: testToken}, server, noted(&calls))

			s.Require().NoError(method.call(s.T().Context(), a))

			want := method.reads
			if method.changes != "" {
				want = []string{method.changes}
			}
			s.Equal(want, calls)
			s.Len(server.queries, len(calls), "a request went around API.send")
			for _, id := range calls {
				b := binding(operations[id]())
				s.Equal(method.changes != "", b.meta().changes(), id)
			}
		})
	}
}

func TestRequests(t *testing.T) {
	suite.Run(t, new(RequestsSuite))
}
