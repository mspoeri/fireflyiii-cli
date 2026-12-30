package firefly

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// getAccount is the only lookup whose answer matters: a report ignores some types of accounts.
const getAccount = "getAccount"

// The types of accounts, as in the attribute type of an account. The type of loans, debts and mortgages is liabilities.
const (
	typeAsset       = "asset"
	typeLiabilities = "liabilities"
	typeExpense     = "expense"
	typeRevenue     = "revenue"
)

// reportAccounts returns the types of accounts by which the operation filters, or nil if it is not a report. Firefly
// III ignores the other types (GenericRequest.php and the controllers of Insight, ExportRequest.php).
func (m *operationMeta) reportAccounts() []string {
	switch {
	case m.ID == "exportTransactions":
		return []string{typeAsset}
	case m.ID == "insightExpenseExpense":
		return []string{typeAsset, typeLiabilities, typeExpense}
	case m.ID == "insightIncomeRevenue":
		return []string{typeAsset, typeLiabilities, typeRevenue}
	case strings.HasPrefix(m.Path, "/v1/insight/"):
		return []string{typeAsset, typeLiabilities}
	default:
		return nil
	}
}

// paramUsage returns the description of a query parameter, with the value of [operationMeta.queryDefault]. For a
// report, the API description says that wrong accounts are ignored, but [API.checkReportIDs] refuses them.
func (m *operationMeta) paramUsage(param client.QueryMeta) string {
	usage := oneLine(param.Usage)
	if value := m.queryDefault(param.Name); value != "" {
		usage += " Without it, ff3 sends " + value + ": withdrawals, deposits and transfers."
	}
	if m.reportAccounts() == nil {
		return usage
	}

	return strings.NewReplacer(
		"Other account ID's will be ignored.", "Other account ID's are refused.",
		"Other types will be silently dropped.", "Other types are refused.",
	).Replace(usage)
}

// lookupOperation returns the operation that reads an entry of the query parameter of a report, or an empty string if
// its values are not looked up. tags[] is one of these: the server looks for the name of a tag before its ID.
func lookupOperation(param string) string {
	switch param {
	case "accounts", "accounts[]":
		return getAccount
	case "bills[]":
		return "getBill"
	case "budgets[]":
		return "getBudget"
	case "categories[]":
		return "getCategory"
	default:
		return ""
	}
}

// checkReportIDs looks up the IDs by which a report filters. Firefly III ignores a wrong one, and without another one
// the report has the data of everything. For any other operation, it sends nothing.
func (a *API) checkReportIDs(ctx context.Context, meta *operationMeta, query map[string][]string) error {
	accepted := meta.reportAccounts()
	if accepted == nil {
		return nil
	}
	for _, param := range meta.Query {
		if lookupOperation(param.Name) == "" {
			continue
		}
		var checked []string
		// The export takes all IDs in one text.
		for id := range strings.SplitSeq(strings.Join(query[param.Name], ","), ",") {
			if id = strings.TrimSpace(id); id == "" || slices.Contains(checked, id) {
				continue
			}
			if err := a.checkReportID(ctx, param.Name, id, accepted); err != nil {
				return err
			}
			checked = append(checked, id)
		}
	}

	return nil
}

func (a *API) checkReportID(ctx context.Context, param, id string, accepted []string) error {
	missing := fmt.Errorf("%w: %w", port.ErrNotFound,
		&port.InvalidRequestError{Param: param, Reason: "the ID " + id + " does not exist"})
	if invalidPathID(id) != "" { // too large: the server would look up another ID
		return missing
	}
	operation := lookupOperation(param)
	result, err := a.Call(ctx, port.FireflyRequest{OperationID: operation, Args: []string{id}})
	if errors.Is(err, port.ErrNotFound) {
		return missing
	}
	if err != nil {
		return err
	}
	answer, err := readAnswer(result)
	if err != nil || operation != getAccount {
		return err
	}
	data, _ := answer.object(keyData)
	attributes, _ := data.object(keyAttributes)
	kind, ok := attributes.text("type")
	if !ok {
		return fmt.Errorf("%w: no account type", port.ErrAnswer)
	}
	if !slices.Contains(accepted, kind) {
		return &port.InvalidRequestError{Param: param, Reason: fmt.Sprintf(
			"the account %s has the type %s, which Firefly III ignores here; accepted: %s",
			id, kind, strings.Join(accepted, ", "))}
	}

	return nil
}
