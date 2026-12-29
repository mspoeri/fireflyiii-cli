//go:build integration

package compose_test

import (
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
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
		s.Equal(d.help(command, r), withoutFixedTexts(help), "help %s", command)
	}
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
