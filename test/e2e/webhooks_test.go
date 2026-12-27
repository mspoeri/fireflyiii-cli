//go:build e2e

package e2e_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// webhookURL is the URL of every webhook of the tests: a port of the Firefly III container on which nothing listens.
// Firefly III delivers a message right after the answer that created it; the connection is refused at once, so no
// delivery leaves the container and every delivery adds a failed attempt.
const webhookURL = "https://127.0.0.1:9/e2e-hook"

const (
	// deliveryTimeout is the longest wait for the attempt of a delivery, which is refused at once.
	deliveryTimeout = 10 * time.Second
	// deliveryInterval is the wait between two looks for the attempt.
	deliveryInterval = 200 * time.Millisecond
)

// webhookTriggers is the value list of the body enum WebhookTrigger, sorted by name as the CLI prints it.
const webhookTriggers = "ANY, DESTROY_BUDGET, DESTROY_TRANSACTION, STORE_BUDGET, STORE_TRANSACTION, " +
	"STORE_UPDATE_BUDGET_LIMIT, UPDATE_BUDGET, UPDATE_TRANSACTION"

// webhookStoreFields returns the body fields of `webhooks store`, the properties of WebhookStore in the spec, sorted
// by name as the operation help prints them.
func webhookStoreFields() []string {
	return []string{"active", "deliveries", "responses", "title", "triggers", "url"}
}

// webhookUpdateFields returns the body fields of `webhooks update`, the properties of WebhookUpdate in the spec,
// sorted by name.
func webhookUpdateFields() []string {
	return []string{"active", "deliveries", "responses", "title", "triggers", "url"}
}

// unauthenticatedLine is the stderr line of a run on a webhook id that does not exist: 6.7.23 answers 401
// `Unauthenticated.` instead of the 404 of the spec, also with the owner's valid token. The answer to a wrong token is
// the same, so the hint names both.
const unauthenticatedLine = `(?m)^error: firefly api: unauthorized: Unauthenticated\.; check FIREFLY_TOKEN, ` +
	`or <id> if FIREFLY_TOKEN is right$`

// WebhooksSuite covers the webhooks group. Webhooks belong to the owner, whom all suites share, so every test works
// only on webhooks it created itself. They are inactive, so the transactions of other suites do not fire them, and
// they point at [webhookURL]. `webhooks trigger-transaction` creates a message for an inactive webhook too, before it
// answers, and delivers it right after the answer, which adds an attempt. The message and attempt tests require both.
// Transactions are booked in December 2026 on the test's own accounts.
type WebhooksSuite struct {
	groupSuite
}

// newWebhookTitle returns a unique webhook title.
func newWebhookTitle() string {
	return "e2e webhook " + randomSuffix()
}

// webhook returns the body of an inactive webhook titled title on stored transactions, with the plural fields that
// the server needs (docs/firefly-iii-api.md, "Required fields").
func webhook(title string) map[string]any {
	return map[string]any{
		"title":      title,
		"url":        webhookURL,
		"active":     false,
		"triggers":   []any{"STORE_TRANSACTION"},
		"responses":  []any{"TRANSACTIONS"},
		"deliveries": []any{"JSON"},
	}
}

// storeWebhook creates the webhook of [webhook] with a unique title on f through the API, not the CLI, and returns
// its id and title.
func (s *WebhooksSuite) storeWebhook(f *firefly) (string, string) {
	s.T().Helper()

	title := newWebhookTitle()

	return s.str(s.apiStore(f, "/v1/webhooks", s.jsonBody(webhook(title))), "id"), title
}

// webhookIDs returns the ids of all webhooks on f, read through the API.
func (s *WebhooksSuite) webhookIDs(f *firefly) []string {
	s.T().Helper()

	return s.ids(s.apiAll(f, "/v1/webhooks", nil))
}

// webhookAttributes returns the attributes of the existing webhook id on f, read through the API.
func (s *WebhooksSuite) webhookAttributes(f *firefly, id string) any {
	s.T().Helper()

	data := s.apiData(f, "/v1/webhooks/"+id)
	s.Require().NotNil(data, "webhook %s", id)

	return s.field(data, "attributes")
}

// webhookTitles returns the titles of all webhooks on f, read through the API.
func (s *WebhooksSuite) webhookTitles(f *firefly) []string {
	s.T().Helper()

	webhooks := s.apiAll(f, "/v1/webhooks", nil)
	titles := make([]string, 0, len(webhooks))
	for _, item := range webhooks {
		titles = append(titles, s.str(item, "attributes", "title"))
	}

	return titles
}

// storeOwnTransaction books a withdrawal from a new own asset account on f through the API, not the CLI, and returns
// the id of its transaction group, the transactionId of `webhooks trigger-transaction`.
func (s *WebhooksSuite) storeOwnTransaction(f *firefly) string {
	s.T().Helper()

	group, _ := s.storeTransaction(f, withdrawal(s.storeAccount(f), "e2e webhook "+randomSuffix(), "2026-12-03", "1"))

	return group
}

// apiPost sends POST /api+path without a body of its own on f through the API, not the CLI, and requires 204. The body
// `{}` only makes the test client send a Content-Type, which the server requires on every POST.
func (s *WebhooksSuite) apiPost(f *firefly, path string) {
	s.T().Helper()

	status, res := s.api(f, http.MethodPost, path, "{}")
	s.Require().Equal(http.StatusNoContent, status, "POST %s: %v", path, res)
}

// triggered stores an own webhook and an own transaction on f and triggers the webhook for the transaction through
// the API, not the CLI. It returns the id of the webhook.
func (s *WebhooksSuite) triggered(f *firefly) string {
	s.T().Helper()

	id, _ := s.storeWebhook(f)
	s.apiPost(f, "/v1/webhooks/"+id+"/trigger-transaction/"+s.storeOwnTransaction(f))

	return id
}

// messageIDs returns the ids of the messages of the webhook id on f, read through the API.
func (s *WebhooksSuite) messageIDs(f *firefly, id string) []string {
	s.T().Helper()

	return s.ids(s.apiAll(f, "/v1/webhooks/"+id+"/messages", nil))
}

// attemptIDs returns the ids of the attempts of the message messageID of the webhook id on f, read through the API.
func (s *WebhooksSuite) attemptIDs(f *firefly, id, messageID string) []string {
	s.T().Helper()

	return s.ids(s.apiAll(f, "/v1/webhooks/"+id+"/messages/"+messageID+"/attempts", nil))
}

// message returns the id of a message of the triggered own webhook id on f and fails the test if there is none.
func (s *WebhooksSuite) message(f *firefly, id string) string {
	s.T().Helper()

	messages := s.messageIDs(f, id)
	s.Require().NotEmpty(messages, "webhook %s has no message", id)

	return messages[0]
}

// attempt returns the id of a message of the triggered own webhook id on f and the id of an attempt of that message.
// The delivery that adds the attempt runs after the answer to the trigger, so attempt waits for it, and fails the
// test if there is no attempt after [deliveryTimeout].
func (s *WebhooksSuite) attempt(f *firefly, id string) (string, string) {
	s.T().Helper()

	messageID := s.message(f, id)
	attempts := s.attemptIDs(f, id, messageID)
	for deadline := time.Now().Add(deliveryTimeout); len(attempts) == 0 && time.Now().Before(deadline); {
		time.Sleep(deliveryInterval)
		attempts = s.attemptIDs(f, id, messageID)
	}
	s.Require().NotEmpty(attempts, "message %s of webhook %s has no attempt after %s", messageID, id, deliveryTimeout)

	return messageID, attempts[0]
}

// apiStatus returns the status code of GET /api+path on f, read through the API.
func (s *WebhooksSuite) apiStatus(f *firefly, path string) int {
	s.T().Helper()

	status, _ := s.api(f, http.MethodGet, path, "")

	return status
}

func (s *WebhooksSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		title := newWebhookTitle()

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(webhook(title))}, "webhooks", "store"))

		s.Equal("webhooks", s.str(stored, "data", "type"))
		s.Equal(title, s.str(stored, "data", "attributes", "title"))
		s.Equal(webhookURL, s.str(stored, "data", "attributes", "url"))
		s.Equal(false, s.field(stored, "data", "attributes", "active"))
		s.Equal([]any{"STORE_TRANSACTION"}, s.field(stored, "data", "attributes", "triggers"))
		s.Equal([]any{"TRANSACTIONS"}, s.field(stored, "data", "attributes", "responses"))
		s.Equal([]any{"JSON"}, s.field(stored, "data", "attributes", "deliveries"))
		s.Contains(s.webhookIDs(shared), s.str(stored, "data", "id"), "the webhook must exist")
	})

	// The required list of WebhookStore names the singular fields, which the schema does not define and the server
	// rejects (docs/firefly-iii-api.md, "Required fields"); the strict check stops them before sending.
	s.Run("store rejects the singular fields of the stale required list with exit code 2 and sends nothing", func() {
		title := newWebhookTitle()
		body := map[string]any{
			"title": title, "url": webhookURL, "trigger": "STORE_TRANSACTION", "response": "TRANSACTIONS",
			"delivery": "JSON",
		}

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "webhooks", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: delivery, response, trigger")
		s.NotContains(s.webhookTitles(shared), title, "the webhook must not exist")
	})

	s.Run("store rejects a field of the wrong JSON type with exit code 2 and sends nothing", func() {
		title := newWebhookTitle()
		body := webhook(title)
		body["active"] = "no"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "webhooks", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: active: expected boolean, got string")
		s.NotContains(s.webhookTitles(shared), title, "the webhook must not exist")
	})

	s.Run("store rejects an array where the schema has one with exit code 2 and sends nothing", func() {
		title := newWebhookTitle()
		body := webhook(title)
		body["triggers"] = "STORE_TRANSACTION"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "webhooks", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: triggers: expected array, got string")
		s.NotContains(s.webhookTitles(shared), title, "the webhook must not exist")
	})

	s.Run("store rejects a trigger outside the enum with its item path and sends nothing", func() {
		title := newWebhookTitle()
		body := webhook(title)
		body["triggers"] = []any{"STORE_TRANSACTION", "BOGUS"}

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "webhooks", "store")

		s.requireUsage(res, `error: usage error: -: invalid request: triggers[1]: invalid value "BOGUS", expected one of `+
			webhookTriggers)
		s.NotContains(s.webhookTitles(shared), title, "the webhook must not exist")
	})

	s.Run("store with an empty input is a usage error", func() {
		s.requireUsage(s.runWith(shared, cliInput{stdin: ""}, "webhooks", "store"),
			"error: usage error: -: invalid request: no JSON value")
	})

	s.Run("a webhook without a title is rejected with the field message", func() {
		body := webhook("")
		delete(body, "title")

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "webhooks", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The title field is required\.\n`+
			`  title: The title field is required\.$`)
	})

	s.Run("a taken title is rejected with the field message", func() {
		_, taken := s.storeWebhook(shared)

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(webhook(taken))}, "webhooks", "store")

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: This name is already in use\.\n`+
			`  title: This name is already in use\.$`)
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		titles := []string{newWebhookTitle(), newWebhookTitle(), newWebhookTitle()}
		var stdin strings.Builder
		for i, title := range titles {
			body := webhook(title)
			if i == 1 {
				body["bogus"] = 1
			}
			stdin.WriteString(`{"body":` + s.jsonBody(body) + "}\n")
		}

		res := s.runWith(shared, cliInput{stdin: stdin.String()}, "webhooks", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Equal(titles[i], s.str(s.decodeJSON(lines[i].Body), "data", "attributes", "title"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		stored := s.webhookTitles(shared)
		s.Contains(stored, titles[0])
		s.NotContains(stored, titles[1], "the webhook of the invalid line must not exist")
		s.Contains(stored, titles[2])
	})
}

func (s *WebhooksSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the webhook by id", func() {
		id, title := s.storeWebhook(shared)

		got := s.requireJSON(s.run(shared, "webhooks", "get", id))

		s.Equal("webhooks", s.str(got, "data", "type"))
		s.Equal(id, s.str(got, "data", "id"))
		s.Equal(title, s.str(got, "data", "attributes", "title"))
	})

	// 6.7.23 answers 401 for a webhook id that does not exist, not the 404 of the spec.
	s.Run("get of an unknown id is unauthorized on 6.7.23", func() {
		s.requireFailure(s.run(shared, "webhooks", "get", unknownID), 1, unauthenticatedLine)
	})

	s.Run("get without the id is a usage error", func() {
		s.requireUsage(s.run(shared, "webhooks", "get"),
			"error: usage error: webhooks get: missing argument <id>, see 'ff3 help webhooks get'")
	})

	s.Run("a flag of another operation after the id is an unexpected argument without a hint", func() {
		id, _ := s.storeWebhook(shared)

		s.requireUsage(s.run(shared, "webhooks", "get", id, "--limit", "1"),
			`error: usage error: webhooks get: unexpected argument "--limit", see 'ff3 help webhooks get'`)
	})
}

func (s *WebhooksSuite) TestList() {
	shared := s.env.shared
	first, _ := s.storeWebhook(shared)
	second, _ := s.storeWebhook(shared)

	s.Run("list contains the own webhooks", func() {
		s.Subset(s.ids(s.allPages(shared, "webhooks", "list")), []string{first, second})
	})

	s.Run("list pages by the paging flags", func() {
		s.requirePaged([]string{first, second}, func(page string) any {
			return s.requireJSON(s.run(shared, "webhooks", "list", "--page", page, "--limit", "1"))
		})
	})

	s.Run("a limit that is not a number is a usage error", func() {
		s.requireUsage(s.run(shared, "webhooks", "list", "--limit", "ten"),
			`error: usage error: webhooks list: --limit: invalid value "ten", expected integer`)
	})
}

func (s *WebhooksSuite) TestUpdate() {
	shared := s.env.shared

	// 6.7.23 requires triggers, responses and deliveries on every update, although WebhookUpdate requires nothing.
	s.Run("update takes the JSON body from stdin and the change is visible", func() {
		id, _ := s.storeWebhook(shared)
		title := newWebhookTitle()
		body := webhook(title)
		delete(body, "url")
		body["triggers"] = []any{"UPDATE_TRANSACTION"}

		updated := s.requireJSON(s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "webhooks", "update", id))

		s.Equal(title, s.str(updated, "data", "attributes", "title"))
		s.Equal([]any{"UPDATE_TRANSACTION"}, s.field(updated, "data", "attributes", "triggers"))
		attributes := s.webhookAttributes(shared, id)
		s.Equal(title, s.str(attributes, "title"))
		s.Equal([]any{"UPDATE_TRANSACTION"}, s.field(attributes, "triggers"))
	})

	// The server sends the triggers error first; the CLI prints the fields sorted.
	s.Run("an update of the title alone is rejected with one line per field, sorted", func() {
		id, title := s.storeWebhook(shared)

		res := s.runWith(shared, cliInput{stdin: `{"title":"` + newWebhookTitle() + `"}`}, "webhooks", "update", id)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The triggers field is required\. `+
			`\(and 2 more errors\)\n`+
			`  deliveries: The deliveries field is required\.\n`+
			`  responses: The responses field is required\.\n`+
			`  triggers: The triggers field is required\.$`)
		s.Equal(title, s.str(s.webhookAttributes(shared, id), "title"), "the webhook must be unchanged")
	})

	s.Run("update rejects an unknown body field with exit code 2 and sends nothing", func() {
		id, title := s.storeWebhook(shared)
		body := webhook(newWebhookTitle())
		body["trigger"] = "STORE_TRANSACTION"

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(body)}, "webhooks", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: trigger")
		s.Equal(title, s.str(s.webhookAttributes(shared, id), "title"), "the webhook must be unchanged")
	})

	s.Run("update of a get response needs stripping to the update schema", func() {
		id, title := s.storeWebhook(shared)
		got := s.requireJSON(s.run(shared, "webhooks", "get", id))
		attributes, ok := s.field(got, "data", "attributes").(map[string]any)
		s.Require().True(ok)
		attributes["title"] = newWebhookTitle()

		res := s.runWith(shared, cliInput{stdin: s.jsonBody(attributes)}, "webhooks", "update", id)

		s.requireUsage(res, "error: usage error: -: invalid request: unknown fields: "+
			s.unknownFields(attributes, webhookUpdateFields()))
		s.Equal(title, s.str(s.webhookAttributes(shared, id), "title"), "the webhook must be unchanged")

		stripped := s.withoutNulls(attributes, webhookUpdateFields())
		res = s.runWith(shared, cliInput{stdin: s.jsonBody(stripped)}, "webhooks", "update", id)

		s.Equal(attributes["title"], s.str(s.requireJSON(res), "data", "attributes", "title"))
		s.Equal(attributes["title"], s.str(s.webhookAttributes(shared, id), "title"))
	})

	s.Run("update of an unknown id is unauthorized on 6.7.23", func() {
		res := s.runWith(shared, cliInput{stdin: s.jsonBody(webhook(newWebhookTitle()))}, "webhooks", "update",
			unknownID)

		s.requireFailure(res, 1, unauthenticatedLine)
	})
}

func (s *WebhooksSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the own webhook and prints nothing", func() {
		id, _ := s.storeWebhook(shared)

		res := s.run(shared, "webhooks", "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.NotContains(s.webhookIDs(shared), id, "the webhook must be deleted")
	})

	s.Run("delete of an unknown id is unauthorized on 6.7.23", func() {
		s.requireFailure(s.run(shared, "webhooks", "delete", unknownID), 1, unauthenticatedLine)
	})

	s.Run("delete --batch takes the ids from the path of each envelope and reports each result", func() {
		first, _ := s.storeWebhook(shared)
		second, _ := s.storeWebhook(shared)
		stdin := `{"path":{"id":"` + first + `"}}` + "\n" + `{"path":{"id":"` + unknownID + `"}}` + "\n" +
			`{"path":{"id":"` + second + `"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "webhooks", "delete", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("empty", lines[i].Kind)
		}
		s.Equal("failed", lines[1].Result)
		s.Equal("unauthorized", lines[1].Kind)
		s.Equal("Unauthenticated.", lines[1].Error)
		ids := s.webhookIDs(shared)
		s.NotContains(ids, first, "the first webhook must be deleted")
		s.NotContains(ids, second, "the second webhook must be deleted")
	})
}

func (s *WebhooksSuite) TestSubmit() {
	shared := s.env.shared

	s.Run("submit of the own webhook exits 0 and prints nothing", func() {
		id := s.triggered(shared)

		res := s.run(shared, "webhooks", "submit", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
	})

	s.Run("submit of an unknown id is unauthorized on 6.7.23", func() {
		s.requireFailure(s.run(shared, "webhooks", "submit", unknownID), 1, unauthenticatedLine)
	})

	s.Run("submit takes no input", func() {
		id, _ := s.storeWebhook(shared)

		s.requireUsage(s.run(shared, "webhooks", "submit", id, "-"),
			`error: usage error: webhooks submit: unexpected argument "-", see 'ff3 help webhooks submit'`)
	})
}

func (s *WebhooksSuite) TestTriggerTransaction() {
	shared := s.env.shared

	s.Run("trigger-transaction of the own webhook for an own transaction exits 0 and prints nothing", func() {
		id, _ := s.storeWebhook(shared)
		transaction := s.storeOwnTransaction(shared)

		res := s.run(shared, "webhooks", "trigger-transaction", id, transaction)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Len(s.messageIDs(shared, id), 1, "the trigger must create one message")
	})

	s.Run("trigger-transaction for an unknown transaction is not found", func() {
		id, _ := s.storeWebhook(shared)

		s.requireNotFound(s.run(shared, "webhooks", "trigger-transaction", id, unknownID))
	})

	s.Run("trigger-transaction without the transaction id is a usage error", func() {
		id, _ := s.storeWebhook(shared)

		s.requireUsage(s.run(shared, "webhooks", "trigger-transaction", id),
			"error: usage error: webhooks trigger-transaction: missing argument <transactionId>, "+
				"see 'ff3 help webhooks trigger-transaction'")
	})
}

func (s *WebhooksSuite) TestGetMessages() {
	shared := s.env.shared
	id := s.triggered(shared)

	s.Run("get-messages prints a JSON list of the messages of the own webhook", func() {
		messageID := s.message(shared, id)

		messages := s.items(s.requireJSON(s.run(shared, "webhooks", "get-messages", id)), "data")

		s.Contains(s.ids(messages), messageID)
		for _, item := range messages {
			s.Equal("webhook_messages", s.str(item, "type"))
			s.Equal(id, s.str(item, "attributes", "webhook_id"))
		}
	})

	// The overlay adds --limit and --page (docs/firefly-iii-api.md, "Query parameters"); the server echoes both.
	s.Run("get-messages passes the paging flags", func() {
		list := s.requireJSON(s.run(shared, "webhooks", "get-messages", "--limit", "1", "--page", "2", id))

		s.items(list, "data")
		s.Equal(json.Number("1"), s.field(list, "meta", "pagination", "per_page"))
		s.Equal(json.Number("2"), s.field(list, "meta", "pagination", "current_page"))
	})

	s.Run("a page that is not a number is a usage error", func() {
		s.requireUsage(s.run(shared, "webhooks", "get-messages", "--page", "x", id),
			`error: usage error: webhooks get-messages: --page: invalid value "x", expected integer`)
	})

	s.Run("get-messages of an unknown webhook is unauthorized on 6.7.23", func() {
		s.requireFailure(s.run(shared, "webhooks", "get-messages", unknownID), 1, unauthenticatedLine)
	})
}

func (s *WebhooksSuite) TestGetSingleMessage() {
	shared := s.env.shared
	id := s.triggered(shared)

	s.Run("get-single-message prints a message of the own webhook", func() {
		messageID := s.message(shared, id)

		got := s.requireJSON(s.run(shared, "webhooks", "get-single-message", id, messageID))

		s.Equal("webhook_messages", s.str(got, "data", "type"))
		s.Equal(messageID, s.str(got, "data", "id"))
		s.Equal(id, s.str(got, "data", "attributes", "webhook_id"))
	})

	// 6.7.23 answers a message of another webhook with a server error, not with 404.
	s.Run("get-single-message of a message of another own webhook is a server error on 6.7.23", func() {
		messageID := s.message(shared, id)
		other, _ := s.storeWebhook(shared)

		s.requireFailure(s.run(shared, "webhooks", "get-single-message", other, messageID), 1,
			`(?m)^error: firefly api: server error: Internal Firefly III Exception: 200040: `+
				`Webhook and webhook message are no match$`)
	})

	s.Run("get-single-message of an unknown message of the own webhook is not found", func() {
		s.requireNotFound(s.run(shared, "webhooks", "get-single-message", id, unknownID))
	})

	s.Run("a message id that is not an integer is a usage error", func() {
		s.requireUsage(s.run(shared, "webhooks", "get-single-message", id, "x"),
			`error: usage error: webhooks get-single-message: <messageId>: invalid value "x", expected integer`)
	})

	s.Run("get-single-message without the message id is a usage error", func() {
		s.requireUsage(s.run(shared, "webhooks", "get-single-message", id),
			"error: usage error: webhooks get-single-message: missing argument <messageId>, "+
				"see 'ff3 help webhooks get-single-message'")
	})
}

func (s *WebhooksSuite) TestDeleteMessage() {
	shared := s.env.shared

	s.Run("delete-message removes a message of the own webhook", func() {
		id := s.triggered(shared)
		messageID := s.message(shared, id)

		res := s.run(shared, "webhooks", "delete-message", id, messageID)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Equal(http.StatusNotFound, s.apiStatus(shared, "/v1/webhooks/"+id+"/messages/"+messageID),
			"the message must be deleted")
	})

	s.Run("delete-message of an unknown message of the own webhook is not found", func() {
		id, _ := s.storeWebhook(shared)

		s.requireNotFound(s.run(shared, "webhooks", "delete-message", id, unknownID))
	})
}

func (s *WebhooksSuite) TestGetMessageAttempts() {
	shared := s.env.shared
	id := s.triggered(shared)

	s.Run("get-message-attempts prints a JSON list of the attempts of an own message", func() {
		messageID, attemptID := s.attempt(shared, id)

		attempts := s.items(s.requireJSON(s.run(shared, "webhooks", "get-message-attempts", id, messageID)), "data")

		s.Contains(s.ids(attempts), attemptID)
		for _, item := range attempts {
			s.Equal("webhook_attempts", s.str(item, "type"))
			s.Equal(messageID, s.str(item, "attributes", "webhook_message_id"))
		}
	})

	s.Run("get-message-attempts passes the paging flags", func() {
		messageID := s.message(shared, id)

		list := s.requireJSON(s.run(shared, "webhooks", "get-message-attempts", "--limit", "1", "--page", "2", id,
			messageID))

		s.items(list, "data")
		s.Equal(json.Number("1"), s.field(list, "meta", "pagination", "per_page"))
		s.Equal(json.Number("2"), s.field(list, "meta", "pagination", "current_page"))
	})

	s.Run("get-message-attempts of an unknown message of the own webhook is not found", func() {
		s.requireNotFound(s.run(shared, "webhooks", "get-message-attempts", id, unknownID))
	})

	s.Run("a limit that is not a number is a usage error", func() {
		s.requireUsage(s.run(shared, "webhooks", "get-message-attempts", "--limit", "ten", id, "1"),
			`error: usage error: webhooks get-message-attempts: --limit: invalid value "ten", expected integer`)
	})
}

func (s *WebhooksSuite) TestGetSingleMessageAttempt() {
	shared := s.env.shared
	id := s.triggered(shared)

	s.Run("get-single-message-attempt prints an attempt of an own message", func() {
		messageID, attemptID := s.attempt(shared, id)

		got := s.requireJSON(s.run(shared, "webhooks", "get-single-message-attempt", id, messageID, attemptID))

		s.Equal("webhook_attempts", s.str(got, "data", "type"))
		s.Equal(attemptID, s.str(got, "data", "id"))
		s.Equal(messageID, s.str(got, "data", "attributes", "webhook_message_id"))
	})

	s.Run("an attempt id that is not an integer is a usage error", func() {
		s.requireUsage(s.run(shared, "webhooks", "get-single-message-attempt", id, "1", "x"),
			`error: usage error: webhooks get-single-message-attempt: <attemptId>: invalid value "x", `+
				`expected integer`)
	})

	s.Run("get-single-message-attempt without the attempt id is a usage error", func() {
		s.requireUsage(s.run(shared, "webhooks", "get-single-message-attempt", id, "1"),
			"error: usage error: webhooks get-single-message-attempt: missing argument <attemptId>, "+
				"see 'ff3 help webhooks get-single-message-attempt'")
	})
}

func (s *WebhooksSuite) TestDeleteMessageAttempt() {
	shared := s.env.shared

	s.Run("delete-message-attempt removes an attempt of an own message", func() {
		id := s.triggered(shared)
		messageID, attemptID := s.attempt(shared, id)

		res := s.run(shared, "webhooks", "delete-message-attempt", id, messageID, attemptID)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Equal(http.StatusNotFound,
			s.apiStatus(shared, "/v1/webhooks/"+id+"/messages/"+messageID+"/attempts/"+attemptID),
			"the attempt must be deleted")
	})

	s.Run("delete-message-attempt of an unknown attempt is not found", func() {
		id, _ := s.storeWebhook(shared)

		s.requireNotFound(s.run(shared, "webhooks", "delete-message-attempt", id, unknownID, unknownID))
	})
}

// TestUnauthenticated covers the hint for the answer that 6.7.23 gives both to a wrong token and to a webhook id that
// does not exist.
func (s *WebhooksSuite) TestUnauthenticated() {
	shared := s.env.shared
	wrongToken := map[string]string{"FIREFLY_TOKEN": "wrong"}

	// The webhook is looked up first, so the message names only its id, the first argument.
	for verb, args := range map[string][]string{
		"get-single-message":         {unknownID, "1"},
		"delete-message":             {unknownID, "1"},
		"get-message-attempts":       {unknownID, "1"},
		"get-single-message-attempt": {unknownID, "1", "1"},
		"delete-message-attempt":     {unknownID, "1", "1"},
		"trigger-transaction":        {unknownID, "1"},
	} {
		s.Run(verb+" of an unknown webhook is unauthorized on 6.7.23 and names the id", func() {
			s.requireFailure(s.run(shared, append([]string{"webhooks", verb}, args...)...), 1, unauthenticatedLine)
		})
	}

	s.Run("a wrong token with the id of an own webhook gives the same message", func() {
		id, _ := s.storeWebhook(shared)

		s.requireFailure(s.runWith(shared, cliInput{env: wrongToken}, "webhooks", "get", id), 1, unauthenticatedLine)
	})

	s.Run("a wrong token of a command without an argument names only the token", func() {
		s.requireFailure(s.runWith(shared, cliInput{env: wrongToken}, "webhooks", "list"), 1,
			`(?m)^error: firefly api: unauthorized: Unauthenticated\.; check FIREFLY_TOKEN$`)
	})
}

func (s *WebhooksSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help webhooks lists the verbs of the group", func() {
		res := s.run(shared, "help", "webhooks")

		s.Require().Zero(res.exitCode, res.stderr)
		for _, verb := range []string{
			"delete", "delete-message", "delete-message-attempt", "get", "get-message-attempts", "get-messages",
			"get-single-message", "get-single-message-attempt", "list", "store", "submit", "trigger-transaction",
			"update",
		} {
			s.Contains(res.stdout, verb)
		}
	})

	s.Run("help webhooks store lists the body fields sorted by name", func() {
		s.requireOperationHelp(s.run(shared, "help", "webhooks", "store"), operationHelp{
			usage: "Usage: ff3 [global flags] webhooks store [flags] [input...]",
			flags: []helpFlag{batchFlag()},
			body:  webhookStoreFields(),
		})
	})

	s.Run("webhooks update -h lists the path argument and the body fields sorted by name", func() {
		s.requireOperationHelp(s.run(shared, "webhooks", "update", "-h"), operationHelp{
			usage: "Usage: ff3 [global flags] webhooks update [flags] <id> [input...]",
			args:  []string{"<id>"},
			flags: []helpFlag{batchFlag()},
			body:  webhookUpdateFields(),
		})
	})

	s.Run("help webhooks list lists the paging flags", func() {
		s.requireOperationHelp(s.run(shared, "help", "webhooks", "list"), operationHelp{
			usage: "Usage: ff3 [global flags] webhooks list [flags]",
			flags: []helpFlag{{entry: "--limit integer"}, {entry: "--page integer"}, batchFlag()},
		})
	})

	s.Run("help webhooks get-messages lists the paging flags of the overlay", func() {
		s.requireOperationHelp(s.run(shared, "help", "webhooks", "get-messages"), operationHelp{
			usage: "Usage: ff3 [global flags] webhooks get-messages [flags] <id>",
			args:  []string{"<id>"},
			flags: []helpFlag{{entry: "--limit integer"}, {entry: "--page integer"}, batchFlag()},
		})
	})

	s.Run("help webhooks get-message-attempts lists both path arguments and the paging flags", func() {
		s.requireOperationHelp(s.run(shared, "help", "webhooks", "get-message-attempts"), operationHelp{
			usage: "Usage: ff3 [global flags] webhooks get-message-attempts [flags] <id> <messageId>",
			args:  []string{"<id>", "<messageId>"},
			flags: []helpFlag{{entry: "--limit integer"}, {entry: "--page integer"}, batchFlag()},
		})
	})

	s.Run("help webhooks delete-message-attempt lists the three path arguments in path order", func() {
		s.requireOperationHelp(s.run(shared, "help", "webhooks", "delete-message-attempt"), operationHelp{
			usage: "Usage: ff3 [global flags] webhooks delete-message-attempt [flags] <id> <messageId> " +
				"<attemptId>",
			args:    []string{"<id>", "<messageId>", "<attemptId>"},
			flags:   []helpFlag{batchFlag()},
			changes: true,
		})
	})

	s.Run("help webhooks submit has no body", func() {
		s.requireOperationHelp(s.run(shared, "help", "webhooks", "submit"), operationHelp{
			usage:   "Usage: ff3 [global flags] webhooks submit [flags] <id>",
			args:    []string{"<id>"},
			flags:   []helpFlag{batchFlag()},
			changes: true,
		})
	})

	s.Run("help webhooks trigger-transaction lists both path arguments", func() {
		s.requireOperationHelp(s.run(shared, "help", "webhooks", "trigger-transaction"), operationHelp{
			usage:   "Usage: ff3 [global flags] webhooks trigger-transaction [flags] <id> <transactionId>",
			args:    []string{"<id>", "<transactionId>"},
			flags:   []helpFlag{batchFlag()},
			changes: true,
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "webhooks", "frob"),
			`error: usage error: unknown command "webhooks frob", see 'ff3 help webhooks'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "webhooks"), "error: usage error: no command given, see 'ff3 help webhooks'")
	})
}
