package config

import (
	"cmp"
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
	allFlag         = "all"
	batchFlag       = "batch"
	printFieldsFlag = "print-fields"
	dryRunFlag      = "dry-run"
	yesFlag         = "yes"
	endOfFlags      = "--"
)

var (
	// errNotBoolean is the reason to refuse the value of a switch.
	errNotBoolean = errors.New("expected true or false")
	// errNoValue has the text of the flag package for a flag at the end of the arguments.
	errNoValue = errors.New("flag needs an argument")
	// errGlobalFlag stops the parsing at a global flag behind the command, before its value counts as an argument.
	errGlobalFlag = errors.New("global flag behind the command")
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
	p := operationParser{
		spec: spec, inv: cli.Invocation{Group: spec.Group, Verb: spec.Verb, Query: map[string][]string{}},
	}
	p.addFlags()
	positional, err := p.parse(args)
	if err != nil {
		return p.inv, err
	}
	inv := &p.inv
	if inv.PrintFields {
		if p.fs.NFlag() > 1 || len(positional) > 0 {
			return *inv, operationError(spec, "--"+printFieldsFlag+" takes no other flags or arguments")
		}

		return *inv, nil
	}
	if invalid := p.checkFlags(); invalid != nil {
		return *inv, invalid
	}
	if inv.Batch && !spec.Batch() {
		return *inv, operationError(spec, "--batch not supported")
	}
	load := loadSingle
	if inv.Batch {
		load = loadBatch
	}
	err = load(spec, inv, positional)
	if err == nil {
		err = checkConfirmed(spec, inv)
	}

	return *inv, err
}

// checkConfirmed reports a missing --yes. It is the last check, so that nobody confirms a command line with a mistake.
func checkConfirmed(spec *cli.OperationSpec, inv *cli.Invocation) error {
	if !spec.Confirm || inv.Yes || inv.DryRun {
		return nil
	}

	return operationError(spec, "needs --"+yesFlag+", because it deletes data in bulk")
}

// operationParser parses the arguments behind a verb. Its flags write into inv.
type operationParser struct {
	spec *cli.OperationSpec
	inv  cli.Invocation
	fs   *flag.FlagSet
	// repeated are the flags of a single value that are given again, because keeping one of the values would silently
	// change the request.
	repeated []string
	// quoted is the error for the first flag that is part of an argument or of the value of another flag.
	quoted error
	// refused is the error of the flag that stopped the parsing. The flag package would put its own text around it.
	refused error
}

// parse returns the positional arguments. The flag package stops at each of them, so it is started again behind it,
// until "--" makes the rest literal.
func (p *operationParser) parse(args []string) ([]string, error) {
	var positional []string
	for {
		err := p.fs.Parse(args)
		rest := p.fs.Args()
		parsed := args[:len(args)-len(rest)]
		if missing := missingValue(p.fs, parsed); missing != nil {
			return nil, missing
		}
		p.quoted = cmp.Or(p.quoted, quotedValue(p.spec, p.fs, parsed))
		switch {
		case errors.Is(p.refused, errGlobalFlag):
			return nil, globalFlagError(p.spec, parsed[len(parsed)-1])
		case p.refused != nil:
			return nil, p.refused
		case err != nil:
			return nil, flagError(p.fs, args, err)
		case len(rest) == 0 || endedExplicitly(p.fs, parsed):
			return append(positional, rest...), nil
		default:
			p.quoted = cmp.Or(p.quoted, quotedArgument(p.spec, rest[0]))
			positional = append(positional, rest[0])
			args = rest[1:]
		}
	}
}

// checkFlags reports the first flag given twice, and then a flag inside an argument or the value of another flag.
func (p *operationParser) checkFlags() error {
	if len(p.repeated) > 0 {
		return operationError(p.spec, p.repeated[0]+" given more than once")
	}

	return p.quoted
}

func (p *operationParser) addFlags() {
	p.fs = flag.NewFlagSet(p.spec.Group+" "+p.spec.Verb, flag.ContinueOnError)
	p.fs.SetOutput(io.Discard)
	for i := range p.spec.Params {
		p.addParam(&p.spec.Params[i])
	}
	for _, s := range switches(p.spec, &p.inv) {
		if s.available {
			p.addSwitch(s.name, s.dst)
		}
	}
	for _, name := range GlobalFlags() {
		// As a switch, it is refused without a look at the argument behind it.
		p.fs.BoolFunc(name, "", func(string) error {
			p.refused = errGlobalFlag

			return p.refused
		})
	}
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
		{allFlag, &inv.All, spec.Paged},
		{batchFlag, &inv.Batch, true},
		{printFieldsFlag, &inv.PrintFields, spec.Body == cli.BodyJSON},
		{dryRunFlag, &inv.DryRun, spec.Changes},
		{yesFlag, &inv.Yes, spec.Confirm},
	}
}

func (p *operationParser) addParam(param *cli.ParamSpec) {
	set := func(value string) error {
		if _, ok := p.inv.Query[param.Name]; ok && param.Kind != cli.ParamList {
			p.repeated = append(p.repeated, "--"+param.Flag)
		}
		p.inv.Query[param.Name] = append(p.inv.Query[param.Name], value)

		return nil
	}
	if param.Kind == cli.ParamBool {
		p.fs.BoolFunc(param.Flag, param.Usage, set)
	} else {
		p.fs.Func(param.Flag, param.Usage, set)
	}
}

// addSwitch adds a switch. Given again, it counts as repeated too: with the last value alone, --dry-run --dry-run=false
// would send the request.
func (p *operationParser) addSwitch(name string, dst *bool) {
	given := false
	p.fs.BoolFunc(name, "", func(raw string) error {
		if given {
			p.repeated = append(p.repeated, "--"+name)
		}
		given = true
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return errNotBoolean // flagError words the error
		}
		*dst = value

		return nil
	})
}

// loadBatch takes every positional argument as an input: the values of arguments and flags come from the lines.
func loadBatch(spec *cli.OperationSpec, inv *cli.Invocation, positional []string) error {
	var given []string
	for _, param := range spec.Params {
		if _, ok := inv.Query[param.Name]; ok {
			given = append(given, "--"+param.Flag)
		}
	}
	if inv.All {
		given = append(given, "--"+allFlag)
	}
	if len(given) > 0 {
		return operationError(spec, strings.Join(given, ", ")+" not supported with --batch")
	}
	inv.Inputs = positional

	return nil
}

func loadSingle(spec *cli.OperationSpec, inv *cli.Invocation, positional []string) error {
	if _, ok := inv.Query["page"]; ok && inv.All {
		return operationError(spec, "--page not supported with --"+allFlag)
	}
	count := len(spec.Args)
	if len(positional) < count {
		return operationError(spec, "missing argument <"+spec.Args[len(positional)].Name+">")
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

// globalFlagError describes the global flag arg behind the command.
func globalFlagError(spec *cli.OperationSpec, arg string) error {
	return fmt.Errorf("%w: %s %s: unexpected argument %q; global flags go before the command, see '%s help'",
		apperror.ErrUsage, spec.Group, spec.Verb, cli.ShownArg(arg), programCLI)
}

// quotedArgument returns an error if a switch or a global flag is part of arg, which does not stand behind "--".
func quotedArgument(spec *cli.OperationSpec, arg string) error {
	name := quotedFlag(arg)
	if name == "" {
		return nil
	}

	return operationError(spec, "the flag "+name+" is part of another argument; give it separately, "+
		"or write \""+endOfFlags+"\" before the arguments")
}

// quotedFlag returns the first switch or global flag among the words of arg, without its value, or an empty string.
// Quotes, or a variable in zsh, make one argument of "1 --batch", and the flag would have no effect.
func quotedFlag(arg string) string {
	for word := range strings.FieldsSeq(arg) {
		if isReserved(word) {
			return strings.TrimSuffix(cli.ShownArg(word), "=")
		}
	}

	return ""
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
// inside its value, as in --query "{} --dry-run" or --query "--dry-run {}". A reading operation takes any text, such as
// a search for "pay --yes now". The error does not repeat the value, which can hold a token.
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
