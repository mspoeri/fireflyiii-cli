package handler

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// FireflySpecs names the operations as commands: a group per resource and a verb per operation, sorted by both. The
// rules are in docs/architecture.md, "Names".
func FireflySpecs(operations []port.FireflyOperation) []cli.OperationSpec {
	specs := make([]cli.OperationSpec, 0, len(operations))
	for i := range operations {
		specs = append(specs, fireflySpec(&operations[i]))
	}
	slices.SortFunc(specs, func(a, b cli.OperationSpec) int {
		return cmp.Or(cmp.Compare(a.Group, b.Group), cmp.Compare(a.Verb, b.Verb))
	})

	return specs
}

func fireflySpec(operation *port.FireflyOperation) cli.OperationSpec {
	spec := cli.OperationSpec{
		Group:        operation.Resource,
		Verb:         verbName(operation.ID, operation.Resource),
		OperationID:  operation.ID,
		Summary:      operation.Summary,
		Body:         bodyKind(operation.Body),
		BodyRequired: operation.BodyRequired,
		Changes:      operation.Changes,
		Paged:        operation.Paged,
		Confirm:      slices.Contains(confirmedOperations(), operation.ID),
	}
	if operation.Body == port.BodyJSON {
		spec.BodyFields, spec.BodyShape = fieldNames(operation.BodyFields), bodyShape(operation.BodyFields)
	}
	for _, arg := range operation.Args {
		spec.Args = append(spec.Args, cli.ArgSpec{Name: arg.Name, Usage: arg.Usage, Mask: arg.Mask})
	}
	for i := range operation.Params {
		spec.Params = append(spec.Params, paramSpec(&operation.Params[i]))
	}
	for _, kind := range operation.Results {
		spec.Results = append(spec.Results, resultKind(kind))
	}
	if spec.Batch() {
		spec.BatchExample = exampleLine(operation, spec.Confirm)
	}

	return spec
}

func paramSpec(param *port.FireflyParam) cli.ParamSpec {
	spec := cli.ParamSpec{
		Flag:     flagName(param.Name),
		Name:     param.Name,
		Usage:    param.Usage,
		Type:     typeWord(param.Kind),
		Enum:     param.Enum,
		Required: param.Required,
	}
	switch {
	case param.List:
		spec.Kind = cli.ParamList
	case param.Kind == port.ValueBoolean:
		spec.Kind = cli.ParamBool
	default:
		spec.Kind = cli.ParamString
	}

	return spec
}

func typeWord(kind port.ValueKind) string {
	switch kind {
	case port.ValueInteger:
		return "integer"
	case port.ValueNumber:
		return "number"
	case port.ValueBoolean:
		return "boolean"
	case port.ValueAny:
		return "any"
	default:
		return "string"
	}
}

func bodyKind(kind port.BodyKind) cli.BodyKind {
	switch kind {
	case port.BodyJSON:
		return cli.BodyJSON
	case port.BodyBinary:
		return cli.BodyBinary
	default:
		return cli.BodyNone
	}
}

func resultKind(kind port.ResultKind) cli.ResultKind {
	switch kind {
	case port.ResultJSON:
		return cli.ResultJSON
	case port.ResultBinary:
		return cli.ResultBinary
	default:
		return cli.ResultEmpty
	}
}

// flagName returns the flag of an API parameter: "accounts[]" is --accounts, "apply_rules" is --apply-rules.
func flagName(param string) string {
	return strings.ReplaceAll(strings.TrimSuffix(param, "[]"), "_", "-")
}

// FireflyVerbOverrides returns the verbs that are set by hand, by operation ID, because the rules give a name that
// collides or misleads.
func FireflyVerbOverrides() map[string]string {
	return map[string]string{
		"listSpecificCurrencyExchangeRate":         "get",
		"deleteSpecificCurrencyExchangeRate":       "delete",
		"listSpecificCurrencyExchangeRates":        "list-pair",
		"deleteSpecificCurrencyExchangeRates":      "delete-pair",
		"listSpecificCurrencyExchangeRateOnDate":   "get-on-date",
		"deleteSpecificCurrencyExchangeRateOnDate": "delete-on-date",
		"updateCurrencyExchangeRateByDate":         "update-on-date",
		"listTransactionByBudgetLimit":             "list-limit-transaction",
		"insightTransfers":                         "transfer-asset",
		"primaryCurrency":                          "set-primary",
	}
}

// confirmedOperations returns the IDs of the operations that need --yes, because they delete data in bulk: one call can
// remove everything of a kind or of a user.
func confirmedOperations() []string { return []string{"destroyData", "purgeData", "deleteUser"} }

// groupAliases returns further forms of a group's noun that the operation IDs use.
func groupAliases(group string) [][]string {
	switch group {
	case "autocomplete":
		return [][]string{{"ac"}}
	case "exchange-rates":
		return [][]string{{"currency", "exchange", "rate"}, {"currency", "exchange", "rates"}}
	case "transaction-journals":
		return [][]string{{"journal"}}
	case "rule-groups":
		return [][]string{{"group"}}
	default:
		return nil
	}
}

// verbName derives the verb from the operation ID: its words without the noun of the group, which the group already
// says. "listTransactionByAccount" in the group accounts is "list-transaction".
func verbName(operationID, group string) string {
	if verb, ok := FireflyVerbOverrides()[operationID]; ok {
		return verb
	}
	words := splitWords(operationID)
	nouns := groupNouns(group)
	var verb []string
	for i := 0; i < len(words); {
		length := matchNoun(words[i:], nouns)
		switch {
		case length == 0, i > 0 && words[i-1] == "without":
			verb = append(verb, words[i])
			i++
		default:
			if len(verb) > 0 && verb[len(verb)-1] == "by" {
				verb = verb[:len(verb)-1]
			}
			i += length
		}
	}
	if len(verb) == 0 {
		verb = words
	}

	return strings.Join(verb, "-")
}

// matchNoun returns the number of words of the first noun that words starts with, or 0.
func matchNoun(words []string, nouns [][]string) int {
	for _, noun := range nouns {
		if len(words) >= len(noun) && slices.Equal(words[:len(noun)], noun) {
			return len(noun)
		}
	}

	return 0
}

// groupNouns returns the forms of a group's noun, longest first.
func groupNouns(group string) [][]string {
	var singularForm []string
	for word := range strings.SplitSeq(group, "-") {
		singularForm = append(singularForm, singular(word))
	}
	pluralForm := slices.Clone(singularForm)
	last := len(pluralForm) - 1
	pluralForm[last] = plural(pluralForm[last])

	nouns := append([][]string{singularForm, pluralForm}, groupAliases(group)...)
	slices.SortStableFunc(nouns, func(a, b []string) int { return cmp.Compare(len(b), len(a)) })

	return nouns
}

// splitWords splits a camel-case name into lower-case words. A run of capitals is one word: "getAccountsAC" gives
// get, accounts and ac.
func splitWords(name string) []string {
	runes := []rune(name)
	var words []string
	start := 0
	for i := 1; i < len(runes); i++ {
		if !unicode.IsUpper(runes[i]) {
			continue
		}
		endOfRun := i+1 < len(runes) && !unicode.IsUpper(runes[i+1])
		if !unicode.IsUpper(runes[i-1]) || endOfRun {
			words = append(words, strings.ToLower(string(runes[start:i])))
			start = i
		}
	}

	return append(words, strings.ToLower(string(runes[start:])))
}

func singular(word string) string {
	switch {
	case strings.HasSuffix(word, "ies"):
		return strings.TrimSuffix(word, "ies") + "y"
	case strings.HasSuffix(word, "ches"), strings.HasSuffix(word, "shes"), strings.HasSuffix(word, "xes"):
		return strings.TrimSuffix(word, "es")
	case strings.HasSuffix(word, "ss"):
		return word
	default:
		return strings.TrimSuffix(word, "s")
	}
}

func plural(word string) string {
	switch {
	case strings.HasSuffix(word, "y"):
		return strings.TrimSuffix(word, "y") + "ies"
	case strings.HasSuffix(word, "s"):
		return word
	default:
		return word + "s"
	}
}
