package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"iter"
	"slices"
	"strconv"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

const (
	batchFlag       = "batch"
	printFieldsFlag = "print-fields"
	dryRunFlag      = "dry-run"
	yesFlag         = "yes"
	stdinArg        = "-"
	endOfFlags      = "--"
)

var (
	// errNotBoolean is the reason to refuse the value of a switch. The value precedes it.
	errNotBoolean = errors.New("expected true or false")
	// errNoValue has the text of the flag package for a flag at the end of the arguments.
	errNoValue = errors.New("flag needs an argument")
)

// LoadOperation parses the arguments of a command group: the verb, its flags, its positional arguments and its
// inputs. For a command that is no group of specs it returns the zero value. The flags of an operation have no
// environment variable and no key in the config file, because a forgotten one would silently change requests.
//
// The error matches [apperror.ErrUsage], or [flag.ErrHelp] if the arguments ask for the help of the verb; the
// invocation then names the group and the verb.
func LoadOperation(command string, args []string, specs []cli.OperationSpec) (cli.Invocation, error) {
	if !slices.ContainsFunc(specs, func(s cli.OperationSpec) bool { return s.Group == command }) {
		return cli.Invocation{}, nil
	}
	if len(args) == 0 {
		return cli.Invocation{}, cli.NoVerbError(command)
	}
	i := slices.IndexFunc(specs, func(s cli.OperationSpec) bool { return s.Group == command && s.Verb == args[0] })
	if i < 0 {
		return cli.Invocation{}, cli.UnknownVerbError(command, args[0])
	}

	return parseOperation(&specs[i], args[1:])
}

func parseOperation(spec *cli.OperationSpec, args []string) (cli.Invocation, error) {
	inv := cli.Invocation{Group: spec.Group, Verb: spec.Verb, Query: map[string][]string{}}
	var repeated []string
	fs := operationFlags(spec, &inv, &repeated)
	if err := parse(fs, args); err != nil {
		return inv, err
	}
	parsed := args[:len(args)-fs.NArg()]
	if inv.PrintFields {
		if fs.NFlag() > 1 || fs.NArg() > 0 {
			return inv, operationError(spec, "--"+printFieldsFlag+" takes no other flags or arguments")
		}

		return inv, nil
	}
	if err := checkFlags(spec, fs, parsed, repeated); err != nil {
		return inv, err
	}
	if inv.Batch && !spec.Batch() {
		return inv, operationError(spec, "--batch not supported")
	}
	positional := fs.Args()
	literal := endedExplicitly(fs, parsed)
	load := loadSingle
	if inv.Batch {
		load = loadBatch
	}
	err := load(spec, &inv, positional, literal)
	if err == nil {
		err = checkConfirmed(spec, &inv)
	}

	return inv, err
}

// checkFlags reports the first flag given twice, and then a flag inside the value of another one.
func checkFlags(spec *cli.OperationSpec, fs *flag.FlagSet, parsed, repeated []string) error {
	if len(repeated) > 0 {
		return operationError(spec, repeated[0]+" given more than once")
	}

	return quotedValue(spec, fs, parsed)
}

// checkConfirmed reports a missing --yes. It is the last check, so that nobody confirms a command line with a mistake.
func checkConfirmed(spec *cli.OperationSpec, inv *cli.Invocation) error {
	if !spec.Confirm || inv.Yes || inv.DryRun {
		return nil
	}

	return operationError(spec, "needs --"+yesFlag+", because it deletes data in bulk")
}

// operationFlags returns the flag set of an operation. Its flags write into inv. A flag of a single value that is given
// again goes into repeated, because keeping one of the values would silently change the request; the flag package would
// put its own text around an error.
func operationFlags(spec *cli.OperationSpec, inv *cli.Invocation, repeated *[]string) *flag.FlagSet {
	fs := flag.NewFlagSet(spec.Group+" "+spec.Verb, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	for _, param := range spec.Params {
		set := func(value string) error {
			if _, ok := inv.Query[param.Name]; ok {
				*repeated = append(*repeated, "--"+param.Flag)
			}
			inv.Query[param.Name] = []string{value}

			return nil
		}
		switch param.Kind {
		case cli.ParamBool:
			fs.BoolFunc(param.Flag, param.Usage, set)
		case cli.ParamList:
			fs.Func(param.Flag, param.Usage, func(value string) error {
				inv.Query[param.Name] = append(inv.Query[param.Name], value)

				return nil
			})
		default:
			fs.Func(param.Flag, param.Usage, set)
		}
	}
	for _, s := range switches(spec, inv) {
		if s.available {
			addSwitch(fs, s.name, s.dst, repeated)
		}
	}

	return fs
}

// operationSwitch is a flag that does not come from the API.
type operationSwitch struct {
	name      string
	dst       *bool
	available bool // for the operation
}

// switches returns all switches, also those that the operation does not have.
func switches(spec *cli.OperationSpec, inv *cli.Invocation) []operationSwitch {
	return []operationSwitch{
		{batchFlag, &inv.Batch, true},
		{printFieldsFlag, &inv.PrintFields, spec.Body == cli.BodyJSON},
		{dryRunFlag, &inv.DryRun, spec.Changes},
		{yesFlag, &inv.Yes, spec.Confirm},
	}
}

// addSwitch adds a flag that does not come from the API. Given again, it goes into repeated too: with the last value
// alone, --dry-run --dry-run=false would send the request.
func addSwitch(fs *flag.FlagSet, name string, dst *bool, repeated *[]string) {
	given := false
	fs.BoolFunc(name, "", func(raw string) error {
		if given {
			*repeated = append(*repeated, "--"+name)
		}
		given = true
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return errNotBoolean
		}
		*dst = value

		return nil
	})
}

// loadBatch takes every positional argument as an input: the values of arguments and flags come from the lines.
func loadBatch(spec *cli.OperationSpec, inv *cli.Invocation, positional []string, literal bool) error {
	if len(inv.Query) > 0 {
		var given []string
		for _, param := range spec.Params {
			if _, ok := inv.Query[param.Name]; ok {
				given = append(given, "--"+param.Flag)
			}
		}

		return operationError(spec, strings.Join(given, ", ")+" not supported with --batch")
	}
	if err := checkExtra(spec, inv, positional, literal); err != nil {
		return err
	}
	inv.Inputs = positional

	return nil
}

func loadSingle(spec *cli.OperationSpec, inv *cli.Invocation, positional []string, literal bool) error {
	count := len(spec.Args)
	if len(positional) < count {
		return operationError(spec, "missing argument <"+spec.Args[len(positional)].Name+">")
	}
	if err := checkExtra(spec, inv, positional, literal); err != nil {
		return err
	}
	inv.Args, inv.Inputs = positional[:count], positional[count:]
	if allowed := maxInputs(spec); allowed >= 0 && len(inv.Inputs) > allowed {
		return unexpectedArgument(spec, inv.Inputs[allowed])
	}

	return checkRequired(spec, inv)
}

// checkRequired reports the missing flags of required parameters in one error.
func checkRequired(spec *cli.OperationSpec, inv *cli.Invocation) error {
	var missing []string
	for _, param := range spec.Params {
		if _, ok := inv.Query[param.Name]; param.Required && !ok {
			missing = append(missing, "--"+param.Flag)
		}
	}
	switch len(missing) {
	case 0:
		return nil
	case 1:
		return operationError(spec, "missing flag "+missing[0])
	default:
		return operationError(spec, "missing flags "+strings.Join(missing, ", "))
	}
}

// maxInputs returns how many inputs a single run takes, or -1 for any number.
func maxInputs(spec *cli.OperationSpec) int {
	switch spec.Body {
	case cli.BodyJSON:
		return -1
	case cli.BodyBinary:
		return 1
	default:
		return 0
	}
}

// checkExtra rejects a flag behind the first positional argument, where the flag package no longer reads flags, and one
// inside an argument. After "--" every argument is meant literally.
func checkExtra(spec *cli.OperationSpec, inv *cli.Invocation, positional []string, literal bool) error {
	if literal {
		return nil
	}
	for _, arg := range positional {
		if strings.HasPrefix(arg, "-") && arg != stdinArg {
			return misplacedFlag(spec, inv, arg)
		}
		if name := quotedFlag(arg); name != "" {
			return operationError(spec, "the flag "+name+" is part of another argument; give it separately, "+
				"or write \""+endOfFlags+"\" before the arguments")
		}
	}

	return nil
}

// quotedFlag returns the first switch or global flag behind white space in arg, without its value, or an empty string.
// Quotes, or a variable in zsh, make one argument of "1 --batch", and the flag would have no effect.
func quotedFlag(arg string) string {
	for i, word := range strings.Fields(arg) {
		if (i > 0 || !strings.HasPrefix(arg, word)) && isReserved(word) {
			return strings.TrimSuffix(cli.ShownArg(word), "=")
		}
	}

	return ""
}

// misplacedFlag describes an argument that starts with a dash. It says where a flag belongs only if its place is the
// mistake. Moving --batch would turn the arguments into inputs, and batch mode takes the query from the lines, not from
// flags, so these get no such hint. --dry-run and --yes work before the arguments in both modes.
func misplacedFlag(spec *cli.OperationSpec, inv *cli.Invocation, arg string) error {
	name := flagName(arg)
	isSwitch := spec.Changes && name == dryRunFlag || spec.Confirm && name == yesFlag
	isQuery := slices.ContainsFunc(spec.Params, func(p cli.ParamSpec) bool { return p.Flag == name })
	switch {
	case name == "h", name == "help", isSwitch, isQuery && !inv.Batch:
		return operationError(spec, fmt.Sprintf("unexpected argument %q; flags go before arguments", cli.ShownArg(arg)))
	case !isQuery && slices.Contains(GlobalFlags(), name):
		return fmt.Errorf("%w: %s %s: unexpected argument %q; global flags go before the command, see '%s help'",
			apperror.ErrUsage, spec.Group, spec.Verb, cli.ShownArg(arg), programCLI)
	default:
		return unexpectedArgument(spec, arg)
	}
}

// flagName returns the name of the flag that arg gives by the syntax of the flag package, or an empty string.
func flagName(arg string) string {
	name, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
	if strings.HasPrefix(name, "-") {
		return ""
	}

	return name
}

// missingValue returns an error if a flag in the parsed arguments took a switch or a global flag for its value, as in
// --date --dry-run, where the value has been forgotten or a variable of the shell is empty. In --date=--dry-run it is
// meant as the value.
func missingValue(fs *flag.FlagSet, parsed []string) error {
	for name, value := range separateValues(fs, parsed) {
		if isReserved(value) {
			return fmt.Errorf("%w: %w: -%s, or write --%s=<value>", apperror.ErrInvalidFlag, errNoValue, name, name)
		}
	}

	return nil
}

// quotedValue returns an error if a flag in the parsed arguments of a changing operation has a switch or a global flag
// inside its value, as in --date "2026-01-01 --dry-run". A reading operation takes any text, such as a search for
// "pay --yes now". The error does not repeat the value, which can hold a token.
func quotedValue(spec *cli.OperationSpec, fs *flag.FlagSet, parsed []string) error {
	if !spec.Changes {
		return nil
	}
	for name, value := range separateValues(fs, parsed) {
		if inside := quotedFlag(value); inside != "" {
			return operationError(spec, fmt.Sprintf(
				"the flag %s is part of the value of --%s; give it separately, or write --%s=<value>", inside, name, name))
		}
	}

	return nil
}

// separateValues returns the names of the flags in the parsed arguments that have their value in the next argument, and
// these values.
func separateValues(fs *flag.FlagSet, parsed []string) iter.Seq2[string, string] {
	return func(yield func(name, value string) bool) {
		for i := 0; i < len(parsed)-1; i++ {
			name, _, hasValue := strings.Cut(strings.TrimLeft(parsed[i], "-"), "=")
			if hasValue || isSwitch(fs, name) {
				continue
			}
			i++
			if !yield(name, parsed[i]) {
				return
			}
		}
	}
}

// isReserved tells whether arg is a switch of any operation, a global flag or a request for help. It can have one or
// two dashes and a value of its own.
func isReserved(arg string) bool {
	name, ok := strings.CutPrefix(arg, "-")
	if !ok {
		return false
	}
	name, _, _ = strings.Cut(strings.TrimPrefix(name, "-"), "=")

	return name == "h" || name == "help" || slices.Contains(GlobalFlags(), name) ||
		slices.ContainsFunc(switches(&cli.OperationSpec{}, &cli.Invocation{}), func(s operationSwitch) bool {
			return s.name == name
		})
}

// endedExplicitly reports whether the parsed arguments end in "--" as the end of the flags, not as a flag value.
func endedExplicitly(fs *flag.FlagSet, parsed []string) bool {
	for i := 0; i < len(parsed); i++ {
		if parsed[i] == endOfFlags {
			return true
		}
		name, _, hasValue := strings.Cut(strings.TrimLeft(parsed[i], "-"), "=")
		if !hasValue && !isSwitch(fs, name) {
			i++ // the next argument is the value
		}
	}

	return false
}

func unexpectedArgument(spec *cli.OperationSpec, arg string) error {
	return operationError(spec, fmt.Sprintf("unexpected argument %q", cli.ShownArg(arg)))
}

func operationError(spec *cli.OperationSpec, detail string) error {
	name := spec.Group + " " + spec.Verb

	return fmt.Errorf("%w: %s: %s, see '%s help %s'", apperror.ErrUsage, name, detail, programCLI, name)
}
