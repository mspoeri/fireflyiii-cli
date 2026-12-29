package config

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

// detailIndent precedes the description of an argument or a flag.
const detailIndent = "        "

// CLIUsage returns the function that writes the details of the help: the global flags of the CLI for an empty command,
// the flags of a command, the verbs of a command group of specs, or the whole help of one verb.
func CLIUsage(specs []cli.OperationSpec) cli.Usage {
	return func(w io.Writer, command, verb string) {
		switch {
		case command == "":
			cliSet().WriteUsage(w, "Global flags")
		case command == commandVersion:
			versionSet().WriteUsage(w, "Flags")
		case command == commandInit:
			fmt.Fprintf(w, "\nFlags:\n  --%s\n%s%s\n", dryRunFlag, detailIndent,
				"ask and test everything, print the planned change as JSON, change nothing and exit")
		case verb == "":
			writeVerbs(w, command, specs)
		default:
			for i := range specs {
				if specs[i].Group == command && specs[i].Verb == verb {
					writeOperation(w, &specs[i])
				}
			}
		}
	}
}

// writeVerbs lists the verbs of a command group; it writes nothing for another command.
func writeVerbs(w io.Writer, group string, specs []cli.OperationSpec) {
	width := 0
	for i := range specs {
		if specs[i].Group == group {
			width = max(width, len(specs[i].Verb))
		}
	}
	if width == 0 {
		return
	}
	fmt.Fprint(w, "\nVerbs:\n")
	for i := range specs {
		if specs[i].Group == group {
			fmt.Fprintf(w, "  %-*s %s\n", width, specs[i].Verb, specs[i].Summary)
		}
	}
}

func writeOperation(w io.Writer, spec *cli.OperationSpec) {
	fmt.Fprintf(w, "%s\n\n%s\n", synopsis(spec), spec.Summary)
	if len(spec.Args) > 0 {
		fmt.Fprint(w, "\nArguments:\n")
	}
	for _, arg := range spec.Args {
		fmt.Fprintf(w, "  <%s>\n%s%s\n", arg.Name, detailIndent, arg.Usage)
	}
	writeOperationFlags(w, spec)
	switch spec.Body {
	case cli.BodyJSON:
		fmt.Fprint(w, "\nBody fields (JSON from stdin or files):\n")
		for _, field := range spec.BodyFields {
			if slices.Contains(spec.BodyRequired, field) {
				field += " (required: without it Firefly III loses the current value, which 'get' shows)"
			}
			fmt.Fprintf(w, "  %s\n", field)
		}
	case cli.BodyBinary:
		fmt.Fprint(w, "\nBody: raw bytes from stdin or one file\n")
	default: // no body
	}
	if spec.Example != "" {
		command := strings.Join([]string{programCLI, spec.Group, spec.Verb}, " ")
		fmt.Fprintf(w, "\nExamples:\n  %s --%s %s\n  %s %s\n", command, dryRunFlag, spec.Example, command, spec.Example)
	}
}

func synopsis(spec *cli.OperationSpec) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Usage: %s [global flags] %s %s [flags]", programCLI, spec.Group, spec.Verb)
	for _, arg := range spec.Args {
		fmt.Fprintf(&b, " <%s>", arg.Name)
	}
	switch spec.Body {
	case cli.BodyJSON:
		b.WriteString(" [input...]")
	case cli.BodyBinary:
		b.WriteString(" [input]")
	default: // no input
	}

	return b.String()
}

func writeOperationFlags(w io.Writer, spec *cli.OperationSpec) {
	if len(spec.Params) == 0 && !spec.Batch() && spec.Body != cli.BodyJSON && !spec.Changes {
		return
	}
	fmt.Fprint(w, "\nFlags:\n")
	for i := range spec.Params {
		writeParam(w, &spec.Params[i])
	}
	for _, s := range []struct {
		available   bool
		name, usage string
	}{
		{spec.Paged, allFlag, "read all pages and print them as one list; --limit is the size of the pages it reads"},
		{spec.Batch(), batchFlag, "read NDJSON request envelopes from the inputs, one request per line\n" +
			detailIndent + exampleLabel(spec) + ": " + spec.BatchExample},
		{spec.Body == cli.BodyJSON, printFieldsFlag, "print the fields the body accepts as JSON, send nothing and exit"},
		{spec.Changes, dryRunFlag, dryRunUsage(spec)},
		{spec.Confirm, yesFlag, "confirm that data is deleted in bulk; without it, nothing is sent"},
	} {
		if s.available {
			fmt.Fprintf(w, "  --%s\n%s%s\n", s.name, detailIndent, s.usage)
		}
	}
}

// exampleLabel returns the text in front of the example line. The API description does not name every field that the
// server requires in a body.
func exampleLabel(spec *cli.OperationSpec) string {
	if spec.Body == cli.BodyJSON {
		return "example, Firefly III can require more fields"
	}

	return "example"
}

func dryRunUsage(spec *cli.OperationSpec) string {
	if spec.Tool {
		return "read and check everything, print the planned change as JSON, change nothing and exit"
	}

	return "check the input and print the request as JSON, send nothing and exit"
}

func writeParam(w io.Writer, param *cli.ParamSpec) {
	entry, usage := "--"+param.Flag, param.Usage
	switch param.Kind {
	case cli.ParamBool:
	case cli.ParamList:
		entry += " " + param.Type + " (repeatable)"
	default:
		entry += " " + param.Type
	}
	if param.Required {
		usage = strings.TrimSpace(usage + " (required)")
	}
	fmt.Fprintf(w, "  %s\n%s%s\n", entry, detailIndent, usage)
	if len(param.Enum) > 0 {
		fmt.Fprintf(w, "%sone of: %s\n", detailIndent, strings.Join(param.Enum, ", "))
	}
	if param.Name != param.Flag {
		fmt.Fprintf(w, "%sbatch query key: %s\n", detailIndent, param.Name)
	}
}
