package handler

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// The arguments of the command. Their order decides which transaction is the subject of the link.
const (
	fromArg = "from-id"
	toArg   = "to-id"
)

// typeParam is the parameter with the name of the link type.
const typeParam = "type"

func linkTransactionsSpec() cli.OperationSpec {
	return cli.OperationSpec{
		Verb:        "link-transactions",
		OperationID: port.OperationStoreTransactionLink,
		Summary:     "Link two transactions, for example a refund with its purchase.",
		Args: []cli.ArgSpec{
			{Name: fromArg, Usage: `The ID of the first transaction, the 12 in "12 refunds 7".`},
			{Name: toArg, Usage: `The ID of the second transaction, the 7 in "12 refunds 7".`},
		},
		Params: []cli.ParamSpec{{
			Flag: typeParam, Name: typeParam, Type: typeText, Required: true,
			Usage: "The name of the link type, such as Refund, in upper or lower case.",
		}},
		Results: []cli.ResultKind{cli.ResultJSON},
		Changes: true,
	}
}

// linkTransactions runs `ff3 tools link-transactions` and writes one line about the link.
func (r *fireflyRun) linkTransactions(ctx context.Context) error {
	req := domain.LinkRequest{
		From: r.inv.Args[0], To: r.inv.Args[1], Type: r.inv.Query[typeParam][0], DryRun: r.inv.DryRun,
	}
	if err := r.checkLink(&req); err != nil {
		return requestError(r.spec, "", err)
	}
	link, err := r.svc.LinkTransactions(ctx, req)
	if errors.Is(err, domain.ErrSameTransaction) {
		return requestError(r.spec, "", &port.InvalidRequestError{
			Arg: toArg, Reason: strings.TrimLeft(req.From, "0") + " given twice, " + err.Error(),
		})
	}
	if err != nil {
		return linkError(r.spec, err)
	}
	err = r.writeLine(linkLine(r.spec, &link))
	if err != nil && link.State == domain.LinkCreated {
		return linkError(r.spec, &domain.MaybeLinkedError{Cause: err})
	}

	return err
}

// checkLink returns the first invalid value as a [*port.InvalidRequestError]. The adapter has the rule for IDs.
// The domain checks what is a rule of the command.
func (r *fireflyRun) checkLink(req *domain.LinkRequest) error {
	for _, arg := range []struct{ name, id string }{{fromArg, req.From}, {toArg, req.To}} {
		err := r.svc.Validate(port.FireflyRequest{OperationID: port.OperationGetTransaction, Args: []string{arg.id}})
		if invalid, ok := errors.AsType[*port.InvalidRequestError](err); ok {
			// The error has the name that the argument has in the operation.
			return &port.InvalidRequestError{Arg: arg.name, Reason: invalid.Reason}
		}
		if err != nil {
			return err
		}
	}
	switch {
	case strings.TrimSpace(req.Type) == "":
		return &port.InvalidRequestError{Param: typeParam, Reason: "empty value"}
	case !utf8.ValidString(req.Type):
		return &port.InvalidRequestError{Param: typeParam, Reason: "invalid UTF-8"}
	default:
		return nil
	}
}

// linkLine returns the output for a link. It is a map, because its keys follow the names of the API.
func linkLine(spec *cli.OperationSpec, link *domain.TransactionLink) map[string]any {
	line := map[string]any{
		"command": spec.Group + " " + spec.Verb,
		"result":  linkResult(link.State),
		"type":    link.Type,
		"from":    linkedTransaction(link.From),
		"to":      linkedTransaction(link.To),
		"text":    link.Text,
	}
	if link.ID != "" {
		line["link_id"] = link.ID
	}

	return line
}

func linkResult(state domain.LinkState) string {
	switch state {
	case domain.LinkCreated:
		return "ok"
	case domain.LinkUnchanged:
		return "unchanged"
	default:
		return resultPlanned
	}
}

func linkedTransaction(t domain.LinkedTransaction) map[string]string {
	return map[string]string{"id": t.ID, "journal_id": t.JournalID, "description": t.Description}
}

// linkError describes a failed link in terms of the command line.
func linkError(spec *cli.OperationSpec, err error) error {
	if _, ok := errors.AsType[*domain.SplitTransactionError](err); ok {
		return fmt.Errorf("%w; link one of its splits with 'ff3 transaction-links store'", err)
	}
	if _, ok := errors.AsType[*domain.OrphanLinkError](err); ok {
		return fmt.Errorf("%w; delete it with 'ff3 transaction-links delete'", err)
	}

	// Only callError adds the hints for a lost answer, so it gets the reworded error too.
	if maybe, ok := errors.AsType[*domain.MaybeLinkedError](err); ok {
		err = fmt.Errorf("%w, running the command again is safe: %w", domain.ErrMaybeLinked, maybe.Cause)
	}

	return callError(spec, err)
}
