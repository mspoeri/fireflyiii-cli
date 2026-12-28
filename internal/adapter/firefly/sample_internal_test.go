//go:build unit

package firefly

import (
	"context"
	"io"
	"net/http"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
)

// sampleBindings returns entries as the generator writes them, one per kind of operation, so that the tests of the
// binding, the body check and the call do not depend on which operations are enabled.
func sampleBindings() map[string]func() client.Binding {
	return map[string]func() client.Binding{
		"listAccount": func() client.Binding {
			var params client.ListAccountParams

			return client.Binding{
				Meta: client.OperationMeta{
					ID: "listAccount", Method: "GET",
					Path:    "/v1/accounts",
					Summary: "List all accounts.",
					Args:    []client.ArgMeta{},
					Query: []client.QueryMeta{
						{Name: "limit", Explode: true, Usage: "Number of items per page. The de"},
						{Name: "page", Explode: true, Usage: "Page number. The default paginat"},
						{Name: "active", Explode: true, Usage: "Should the endpoint return only"},
						{Name: "start", Explode: true, Usage: "A date formatted YYYY-MM-DD. May"},
						{Name: "end", Explode: true, Usage: "A date formatted YYYY-MM-DD. Mus"},
						{Name: "date", Explode: true, Usage: "A date formatted YYYY-MM-DD. Whe"},
						{
							Name: "type", Explode: true, Usage: "Optional filter on the account t", Enum: []string{"all", "asset", "cash"},
						},
					},
					Body:      "",
					Responses: []string{"application/vnd.api+json"},
					List:      true,
				},
				Path:   []any{},
				Params: &params,
				Call: func(
					ctx context.Context, c *client.Client, _ string, _ io.Reader,
				) (*http.Response, error) {
					return c.ListAccount(ctx, &params)
				},
			}
		},
		"insightExpenseAsset": func() client.Binding {
			var params client.InsightExpenseAssetParams

			return client.Binding{
				Meta: client.OperationMeta{
					ID: "insightExpenseAsset", Method: "GET",
					Path:    "/v1/insight/expense/asset",
					Summary: "Insight into expenses, grouped by asset account.",
					Args:    []client.ArgMeta{},
					Query: []client.QueryMeta{
						{
							Name: "start", Explode: true, Required: true, Usage: "A date formatted YYYY-MM-DD.\n", Format: "date",
						},
						{
							Name: "end", Explode: true, Required: true, Usage: "A date formatted YYYY-MM-DD.\n", Format: "date",
						},
						{Name: "accounts[]", Explode: true, Usage: "The accounts to be included in t"},
					},
					Body:      "",
					Responses: []string{"application/json"},
				},
				Path:   []any{},
				Params: &params,
				Call: func(
					ctx context.Context, c *client.Client, _ string, _ io.Reader,
				) (*http.Response, error) {
					return c.InsightExpenseAsset(ctx, &params)
				},
			}
		},
		"getAccountsAC": func() client.Binding {
			var params client.GetAccountsACParams

			return client.Binding{
				Meta: client.OperationMeta{
					ID: "getAccountsAC", Method: "GET",
					Path:    "/v1/autocomplete/accounts",
					Summary: "Returns all accounts of the user returned in a basic auto-complete array.",
					Args:    []client.ArgMeta{},
					Query: []client.QueryMeta{
						{Name: "query", Explode: true, Usage: "The autocomplete search query."},
						{Name: "limit", Explode: true, Usage: "The number of items returned."},
						{Name: "date", Explode: true, Usage: "If the account is an asset accou"},
						{Name: "types", Usage: "Optional filter on the account t", Enum: []string{"all", "asset", "cash"}},
					},
					Body:      "",
					Responses: []string{"application/json"},
				},
				Path:   []any{},
				Params: &params,
				Call: func(
					ctx context.Context, c *client.Client, _ string, _ io.Reader,
				) (*http.Response, error) {
					return c.GetAccountsAC(ctx, &params)
				},
			}
		},
		"getBudgetLimit": func() client.Binding {
			var id string
			var limitID int
			var params client.GetBudgetLimitParams

			return client.Binding{
				Meta: client.OperationMeta{
					ID: "getBudgetLimit", Method: "GET",
					Path:    "/v1/budgets/{id}/limits/{limitId}",
					Summary: "Get single budget limit.",
					Args: []client.ArgMeta{
						{Name: "id", Usage: "The ID of the budget. The budget limit MUST be associated to"},
						{Name: "limitId", Usage: "The ID of the budget limit. The budget limit MUST be associa"},
					},
					Query:     []client.QueryMeta{},
					Body:      "",
					Responses: []string{"application/vnd.api+json"},
				},
				Path:   []any{&id, &limitID},
				Params: &params,
				Call: func(
					ctx context.Context, c *client.Client, _ string, _ io.Reader,
				) (*http.Response, error) {
					return c.GetBudgetLimit(ctx, id, limitID, &params)
				},
			}
		},
		"updateAccount": func() client.Binding {
			var id string
			var params client.UpdateAccountParams

			return client.Binding{
				Meta: client.OperationMeta{
					ID: "updateAccount", Method: "PUT",
					Path:    "/v1/accounts/{id}",
					Summary: "Update existing account.",
					Args: []client.ArgMeta{
						{Name: "id", Usage: "The ID of the account."},
					},
					Query:     []client.QueryMeta{},
					Body:      "application/json",
					Responses: []string{"application/vnd.api+json"},
				},
				Path:   []any{&id},
				Params: &params,
				Body:   new(client.AccountUpdate),
				Call: func(
					ctx context.Context, c *client.Client, contentType string, body io.Reader,
				) (*http.Response, error) {
					return c.UpdateAccountWithBody(ctx, id, &params, contentType, body)
				},
			}
		},
		"storeTransaction": func() client.Binding {
			var params client.StoreTransactionParams

			return client.Binding{
				Meta: client.OperationMeta{
					ID: "storeTransaction", Method: "POST",
					Path:      "/v1/transactions",
					Summary:   "Store a new transaction",
					Args:      []client.ArgMeta{},
					Query:     []client.QueryMeta{},
					Body:      "application/json",
					Responses: []string{"application/vnd.api+json"},
				},
				Path:   []any{},
				Params: &params,
				Body:   new(client.TransactionStore),
				Call: func(
					ctx context.Context, c *client.Client, contentType string, body io.Reader,
				) (*http.Response, error) {
					return c.StoreTransactionWithBody(ctx, &params, contentType, body)
				},
			}
		},
		"uploadAttachment": func() client.Binding {
			var id string
			var params client.UploadAttachmentParams

			return client.Binding{
				Meta: client.OperationMeta{
					ID: "uploadAttachment", Method: "POST",
					Path:    "/v1/attachments/{id}/upload",
					Summary: "Upload an attachment.",
					Args: []client.ArgMeta{
						{Name: "id", Usage: "The ID of the attachment."},
					},
					Query:     []client.QueryMeta{},
					Body:      "application/octet-stream",
					Responses: []string{},
				},
				Path:   []any{&id},
				Params: &params,
				Call: func(
					ctx context.Context, c *client.Client, contentType string, body io.Reader,
				) (*http.Response, error) {
					return c.UploadAttachmentWithBody(ctx, id, &params, contentType, body)
				},
			}
		},
		"downloadAttachment": func() client.Binding {
			var id string
			var params client.DownloadAttachmentParams

			return client.Binding{
				Meta: client.OperationMeta{
					ID: "downloadAttachment", Method: "GET",
					Path:    "/v1/attachments/{id}/download",
					Summary: "Download a single attachment.",
					Args: []client.ArgMeta{
						{Name: "id", Usage: "The ID of the attachment."},
					},
					Query:     []client.QueryMeta{},
					Body:      "",
					Responses: []string{"application/octet-stream"},
				},
				Path:   []any{&id},
				Params: &params,
				Call: func(
					ctx context.Context, c *client.Client, _ string, _ io.Reader,
				) (*http.Response, error) {
					return c.DownloadAttachment(ctx, id, &params)
				},
			}
		},
		"deleteAccount": func() client.Binding {
			var id string
			var params client.DeleteAccountParams

			return client.Binding{
				Meta: client.OperationMeta{
					ID: "deleteAccount", Method: "DELETE",
					Path:    "/v1/accounts/{id}",
					Summary: "Permanently delete account.",
					Args: []client.ArgMeta{
						{Name: "id", Usage: "The ID of the account."},
					},
					Query:     []client.QueryMeta{},
					Body:      "",
					Responses: []string{},
				},
				Path:   []any{&id},
				Params: &params,
				Call: func(
					ctx context.Context, c *client.Client, _ string, _ io.Reader,
				) (*http.Response, error) {
					return c.DeleteAccount(ctx, id, &params)
				},
			}
		},
		"getCron": func() client.Binding {
			var cliToken string
			var params client.GetCronParams

			return client.Binding{
				Meta: client.OperationMeta{
					ID: "getCron", Method: "GET",
					Path:    "/v1/cron/{cliToken}",
					Summary: "Cron job endpoint",
					Args: []client.ArgMeta{
						{Name: "cliToken", Usage: "The CLI token of any user in Firefly III, required to run th"},
					},
					Query: []client.QueryMeta{
						{Name: "date", Explode: true, Usage: "A date formatted YYYY-MM-DD. Thi"},
						{Name: "force", Explode: true, Usage: "Forces the cron job to fire, reg"},
					},
					Body:      "",
					Responses: []string{"application/json"},
				},
				Path:   []any{&cliToken},
				Params: &params,
				Call: func(
					ctx context.Context, c *client.Client, _ string, _ io.Reader,
				) (*http.Response, error) {
					return c.GetCron(ctx, cliToken, &params)
				},
			}
		},
		"storeCurrencyExchangeRatesByPair": func() client.Binding {
			var from string
			var to string
			var params client.StoreCurrencyExchangeRatesByPairParams

			return client.Binding{
				Meta: client.OperationMeta{
					ID: "storeCurrencyExchangeRatesByPair", Method: "POST",
					Path:    "/v1/exchange-rates/by-currencies/{from}/{to}",
					Summary: "Store new currency exchange rates under this from/to pair.",
					Args: []client.ArgMeta{
						{Name: "from", Usage: "The currency code of the 'from' currency."},
						{Name: "to", Usage: "The currency code of the 'to' currency."},
					},
					Query:     []client.QueryMeta{},
					Body:      "application/json",
					Responses: []string{"application/vnd.api+json"},
				},
				Path:   []any{&from, &to},
				Params: &params,
				Body:   new(client.CurrencyExchangeRateStoreByPair),
				Call: func(
					ctx context.Context, c *client.Client, contentType string, body io.Reader,
				) (*http.Response, error) {
					return c.StoreCurrencyExchangeRatesByPairWithBody(ctx, from, to, &params, contentType, body)
				},
			}
		},
	}
}
