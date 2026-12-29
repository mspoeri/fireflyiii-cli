package config

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config/internal"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

const (
	allFlag         = "all"
	batchFlag       = "batch"
	printFieldsFlag = "print-fields"
	dryRunFlag      = "dry-run"
	yesFlag         = "yes"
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
		given: map[string]bool{},
	}
	positional, err := p.parse(args)
	if err != nil {
		return p.inv, err
	}
	inv := &p.inv
	if inv.PrintFields {
		if len(p.given) > 1 || len(positional) > 0 {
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

// operationParser parses the arguments behind a verb into inv.
type operationParser struct {
	spec *cli.OperationSpec
	inv  cli.Invocation
	// given holds the names of the flags on the command line.
	given map[string]bool
	// repeated is the error for the first flag of a single value that is given again, because keeping one of the values
	// would silently change the request.
	repeated error
	// quoted is the error for the first flag that is part of an argument or of the value of another flag.
	quoted error
}

// parse returns the positional arguments. Flags can stand between them, until "--" makes the rest literal.
func (p *operationParser) parse(args []string) ([]string, error) {
	defs := p.flags()
	var positional []string
	for {
		rest, ended, err := takeFlags(defs, args)
		if err != nil || ended || len(rest) == 0 {
			return append(positional, rest...), err
		}
		if name := quotedFlag(rest[0]); name != "" {
			p.quoted = cmp.Or(p.quoted, operationError(p.spec, "the flag "+name+" is part of another argument; "+
				"give it separately, or write \""+endOfFlags+"\" before the arguments"))
		}
		positional, args = append(positional, rest[0]), rest[1:]
	}
}

// checkFlags reports the first flag given twice, and then a flag inside an argument or the value of another flag.
func (p *operationParser) checkFlags() error {
	if p.repeated != nil {
		return p.repeated
	}

	return p.quoted
}

// flags returns the flags of the operation. The global flags are among them only to be refused before their value
// counts as an argument, which an error would show.
func (p *operationParser) flags() map[string]flagDef {
	defs := map[string]flagDef{}
	for _, name := range GlobalFlags() {
		defs[name] = flagDef{isSwitch: true, set: func(given givenFlag) error {
			return fmt.Errorf("%w: %s %s: unexpected argument %q; global flags go before the command, see '%s help'",
				apperror.ErrUsage, p.spec.Group, p.spec.Verb, cli.ShownArg(given.last), programCLI)
		}}
	}
	for i := range p.spec.Params {
		param := &p.spec.Params[i]
		defs[param.Flag] = flagDef{isSwitch: param.Kind == cli.ParamBool, set: func(given givenFlag) error {
			p.note(given, param.Kind == cli.ParamList)
			p.inv.Query[param.Name] = append(p.inv.Query[param.Name], given.value)

			return nil
		}}
	}
	for _, s := range switches(p.spec, &p.inv) {
		if s.available {
			defs[s.name] = flagDef{isSwitch: true, set: func(given givenFlag) error {
				p.note(given, false)
				if err := internal.Parse(given.value, s.dst); err != nil {
					return valueError(given, err)
				}

				return nil
			}}
		}
	}

	return defs
}

// note remembers a flag, and the first mistake that is reported only if the rest can be parsed: a flag that is given
// again without being a list, and a switch, a global flag or a guard inside a value, as in --query "{} --dry-run". A
// reading operation takes any text as a value, such as a search for "pay --yes now". No error repeats a value, which
// can hold a token. A switch counts as repeated too: with the last value alone, --dry-run --dry-run=false would send
// the request.
func (p *operationParser) note(given givenFlag, isList bool) {
	if p.given[given.name] && !isList {
		p.repeated = cmp.Or(p.repeated, operationError(p.spec, "--"+given.name+" given more than once"))
	}
	p.given[given.name] = true
	var guards []string
	for i := range p.spec.Params {
		if p.spec.Params[i].Guard {
			guards = append(guards, p.spec.Params[i].Flag)
		}
	}
	if inside := quotedFlag(given.value, guards...); inside != "" && given.separate && p.spec.Changes {
		p.quoted = cmp.Or(p.quoted, operationError(p.spec, fmt.Sprintf(
			"the flag %s is part of the value of --%s; give it separately, or write --%s=<value>",
			inside, given.name, given.name)))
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

func unexpectedArgument(spec *cli.OperationSpec, arg string) error {
	return operationError(spec, fmt.Sprintf("unexpected argument %q", cli.ShownArg(arg)))
}

func operationError(spec *cli.OperationSpec, detail string) error {
	name := spec.Group + " " + spec.Verb

	return fmt.Errorf("%w: %s: %s, see '%s help %s'", apperror.ErrUsage, name, detail, programCLI, name)
}
