//go:build integration

package compose_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

// actingReads returns the GET requests that make the server act, so that they have --dry-run. The spec does not tell.
func actingReads() []string { return []string{"getCron", "testNotification"} }

// bulkDeletions returns the operations that need --yes. The spec does not tell them from other deletions.
func bulkDeletions() []string { return []string{"destroyData", "purgeData", "deleteUser"} }

const (
	helpEntry  = "\n  "
	helpDetail = "\n        "
)

// TestHelp compares the help of every operation with the spec and the overlay, line by line. The texts of the switches
// and the reason behind a required body field are the same for every operation. They are left out here, because
// TestUsage in the package config checks them.
func (s *WireSuite) TestHelp() {
	d := s.readSpec()
	for operation, r := range s.operations(d) {
		command := operation.Group + " " + operation.Verb

		help, stderr, err := s.runRaw(s.T().Context(), nil, "help", operation.Group, operation.Verb)

		s.Require().NoError(err, command)
		s.Empty(stderr, command)
		want := d.help(command, r)
		if isReport(operation) {
			want = refusedAccounts(want)
		}
		if operation.OperationID == "listTransaction" {
			const usage = "Optional filter on the transaction type(s) returned."
			s.Require().Contains(want, usage)
			want = strings.Replace(want, usage,
				usage+" Without it, ff3 sends default: withdrawals, deposits and transfers.", 1)
		}
		s.Equal(want, withoutFixedTexts(help), "help %s", command)
	}
}

// refusedAccounts returns the help of a report. The spec says that Firefly III ignores wrong accounts, but ff3 refuses
// them. If the spec gets another wording, TestUsage of the adapter fails.
func refusedAccounts(help string) string {
	return strings.NewReplacer(
		"Other account ID's will be ignored.", "Other account ID's are refused.",
		"Other types will be silently dropped.", "Other types are refused.",
	).Replace(help)
}

var (
	// switchTexts are the lines below a switch.
	switchTexts = regexp.MustCompile(`(\n {2}--(?:all|batch|print-fields|dry-run|yes))(?:\n {8}.*)+`)
	// requiredReason is a required body field with the reason.
	requiredReason = regexp.MustCompile(`(\n {2}\w+ \(required): .*\)`)
)

func withoutFixedTexts(help string) string {
	return requiredReason.ReplaceAllString(switchTexts.ReplaceAllString(help, "$1"), "$1)")
}

// help returns the help of the command as [withoutFixedTexts] leaves it.
func (d *spec) help(command string, r *route) string {
	var usage, args, flags, body strings.Builder
	usage.WriteString("Usage: ff3 [global flags] " + command + " [flags]")
	for _, parameter := range r.parameters {
		if parameter["in"] == "path" {
			usage.WriteString(" <" + text(parameter["name"]) + ">")
			args.WriteString(helpEntry + "<" + text(parameter["name"]) + ">" + helpDetail + description(parameter))
		} else {
			flags.WriteString(d.flag(parameter))
		}
	}
	for _, name := range r.switches() {
		flags.WriteString(helpEntry + "--" + name)
	}
	switch {
	case r.jsonBody():
		usage.WriteString(" [input...]")
		body.WriteString("\n\nBody fields (JSON from stdin or files):")
		for _, name := range slices.Sorted(maps.Keys(mapping(d.resolve(r.schema)["properties"]))) {
			body.WriteString(helpEntry + name)
			if slices.Contains(r.required, name) {
				body.WriteString(" (required)")
			}
		}
	case len(r.body) > 0:
		usage.WriteString(" [input]")
		body.WriteString("\n\nBody: raw bytes from stdin or one file")
	default: // no body
	}

	help := usage.String() + "\n\n" + oneLine(r.summary)
	if args.Len() > 0 {
		help += "\n\nArguments:" + args.String()
	}
	if flags.Len() > 0 {
		help += "\n\nFlags:" + flags.String()
	}

	return help + body.String() + "\n"
}

// flag returns the entry of a query parameter in the help.
func (d *spec) flag(parameter object) string {
	name, usage := text(parameter["name"]), description(parameter)
	entry := helpEntry + "--" + flagOf(name)
	schema := d.resolve(mapping(parameter["schema"]))
	suffix := ""
	if schema["type"] == "array" {
		schema, suffix = d.resolve(mapping(schema["items"])), " (repeatable)"
	}
	if schema["type"] != "boolean" || suffix != "" {
		entry += " " + text(schema["type"]) + suffix
	}
	if isTrue(parameter["required"]) {
		usage = strings.TrimSpace(usage + " (required)")
	}
	entry += helpDetail + usage
	if values := enumOf(schema); len(values) > 0 {
		entry += helpDetail + "one of: " + strings.Join(values, ", ")
	}
	if flagOf(name) != name {
		entry += helpDetail + "batch query key: " + name
	}

	return entry
}

// switches returns the flags that ff3 adds to those of the spec, in their order.
func (r *route) switches() []string {
	var names []string
	paged := slices.ContainsFunc(r.parameters, func(p object) bool { return p["in"] == "query" && p["name"] == "page" })
	if paged && r.list {
		names = append(names, "all")
	}
	// A line of a batch has room for JSON only, or for no content at all.
	if (len(r.body) == 0 || r.jsonBody()) && (len(r.answers) == 0 || slices.ContainsFunc(r.answers, isJSON)) {
		names = append(names, "batch")
	}
	if r.jsonBody() {
		names = append(names, "print-fields")
	}
	if r.method != http.MethodGet || slices.Contains(actingReads(), r.id) {
		names = append(names, "dry-run")
	}
	if slices.Contains(bulkDeletions(), r.id) {
		names = append(names, "yes")
	}

	return names
}

func (r *route) jsonBody() bool { return slices.ContainsFunc(r.body, isJSON) }

func isJSON(contentType string) bool { return strings.HasSuffix(contentType, "json") }

// flagOf returns the flag of a query parameter, without its dashes.
func flagOf(parameter string) string {
	return strings.ReplaceAll(strings.TrimSuffix(parameter, "[]"), "_", "-")
}

func isTrue(node any) bool {
	value, ok := node.(bool)

	return ok && value
}

func description(node object) string { return oneLine(text(node["description"])) }

func oneLine(text string) string { return strings.ReplaceAll(strings.TrimSpace(text), "\n", " ") }

// enumOf returns the values of an enum as text, in the order of the spec and without null.
func enumOf(schema object) []string {
	var values []string
	for _, value := range listOf(schema["enum"]) {
		if value != nil {
			values = append(values, fmt.Sprint(value))
		}
	}

	return values
}

// TestPrintFields compares the output of --print-fields of every operation with a JSON body with the spec and the
// overlay. It needs neither an address nor a token.
func (s *WireSuite) TestPrintFields() {
	d := s.readSpec()
	tested := 0
	for operation, r := range s.operations(d) {
		if !r.jsonBody() {
			continue
		}
		tested++
		want, err := json.Marshal(d.shape(r.schema, r.method == http.MethodPost, r.required))
		s.Require().NoError(err)

		got, stderr, err := s.runRaw(s.T().Context(), nil, operation.Group, operation.Verb, "--print-fields")

		s.Require().NoError(err, r.id)
		s.Empty(stderr, r.id)
		s.Equal(string(want)+"\n", got, "%s %s --print-fields", operation.Group, operation.Verb)
	}
	s.Positive(tested)
}

// sometimesRequired returns, by the name of the schema, the fields that the spec requires and Firefly III does not
// always need. The function of the same name in shape.go of the adapter has the reasons.
func sometimesRequired() map[string][]string {
	return map[string][]string{
		"RecurrenceRepetitionStore":  {"moment"},
		"RecurrenceTransactionStore": {"source_id", "destination_id"},
		"RuleStore":                  {"rule_group_id"},
		"RuleTriggerStore":           {"value"},
		"TransactionSplitStore":      {"description"},
	}
}

// shape returns what --print-fields shows for a schema. In whole objects, which only a POST needs, the fields that the
// spec requires are marked. The fields in always are marked in any case.
func (d *spec) shape(schema object, whole bool, always []string) any {
	reference := text(schema["$ref"])
	schema = d.resolve(schema)
	fields := mapping(schema["properties"])
	switch {
	case schema["type"] == "array":
		return []any{d.shape(mapping(schema["items"]), whole, nil)}
	case len(fields) == 0:
		return valueShape(schema)
	default: // an object
	}

	sometimes := sometimesRequired()[reference[strings.LastIndex(reference, "/")+1:]]
	shapes := object{}
	for name, field := range fields {
		shape := d.shape(mapping(field), whole, nil)
		resolved := d.resolve(mapping(field))
		optional := isTrue(resolved["nullable"]) || isTrue(resolved["readOnly"]) || isTrue(resolved["writeOnly"]) ||
			slices.Contains(sometimes, name)
		required := whole && slices.Contains(listOf(schema["required"]), any(name)) && !optional
		if value, ok := shape.(string); ok && (required || slices.Contains(always, name)) {
			word, rest, isEnum := strings.Cut(value, ", ")
			shape = word + ", required"
			if isEnum {
				shape = word + ", required, " + rest
			}
		}
		shapes[name] = shape
	}

	return shapes
}

// valueShape returns the text for a value without fields of its own.
func valueShape(schema object) string {
	word := text(schema["type"])
	if word == "" || word == "object" { // several types, or free keys
		return "any"
	}
	if values := enumOf(schema); len(values) > 0 {
		return word + ", one of: " + strings.Join(slices.Sorted(slices.Values(values)), ", ")
	}

	return word
}

// TestRequiredFlags leaves out the required flags of every operation, all of them and each alone. The other flags have
// an empty value, which is refused too, but only after the missing flags.
func (s *WireSuite) TestRequiredFlags() {
	d := s.readSpec()
	tested := 0
	for operation, r := range s.operations(d) {
		var required, others []string
		for _, parameter := range r.parameters {
			switch flag := "--" + flagOf(text(parameter["name"])); {
			case parameter["in"] == "path":
			case isTrue(parameter["required"]):
				required = append(required, flag)
			default:
				others = append(others, flag+"=")
			}
		}
		if len(required) == 0 {
			continue
		}
		tested++
		c := s.call(d, operation, r)
		in := input{command: c.args[:2], args: slices.Concat(others, c.args[len(c.args)-len(operation.Args):])}
		if operation.Confirm {
			in.args = append(in.args, "--yes")
		}
		see := ", see 'ff3 help " + strings.Join(in.command, " ") + "'"
		word := "missing flag "
		if len(required) > 1 {
			word = "missing flags "
		}
		s.refused(in, strings.Join(in.command, " ")+": "+word+strings.Join(required, ", ")+see)

		for i, missing := range required {
			rest := in
			for _, flag := range slices.Delete(slices.Clone(required), i, i+1) {
				rest.args = append([]string{flag + "="}, rest.args...)
			}
			s.refused(rest, ": missing flag "+missing+see)
			rest.args = append([]string{missing + "="}, rest.args...)
			s.refused(rest, ": empty value")
		}
	}
	s.Positive(tested)
}

// TestInvalidEnumValue gives every flag with an enum a value that is not in it. The error lists the values as the help
// does.
func (s *WireSuite) TestInvalidEnumValue() {
	d := s.readSpec()
	tested := 0
	for operation, r := range s.operations(d) {
		for _, parameter := range r.parameters {
			schema := d.resolve(mapping(parameter["schema"]))
			if schema["type"] == "array" {
				schema = d.resolve(mapping(schema["items"]))
			}
			values := enumOf(schema)
			if parameter["in"] != "query" || len(values) == 0 {
				continue
			}
			tested++
			flag := "--" + flagOf(text(parameter["name"]))
			args := slices.DeleteFunc(confirmed(operation, s.call(d, operation, r).args), func(arg string) bool {
				return strings.HasPrefix(arg, flag+"=")
			})
			args = slices.Insert(args, 2, flag+"=bogus")

			stdout, err := s.run(s.T().Context(), nil, args...)

			s.Require().ErrorIs(err, apperror.ErrUsage, args)
			s.Require().EqualError(err, "usage error: "+operation.Group+" "+operation.Verb+": "+flag+
				`: invalid value "bogus", expected one of `+strings.Join(values, ", "))
			s.Empty(stdout, args)
			s.Require().Empty(s.got, args)
		}
	}
	s.Positive(tested)
}
