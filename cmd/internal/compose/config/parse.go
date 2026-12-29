package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

const endOfFlags = "--"

var (
	// errNoValue has the text of the flag package.
	errNoValue = errors.New("flag needs an argument")
	// errPartOfValue is the reason to refuse a value with another flag inside. The names of both flags precede it.
	errPartOfValue = errors.New("part of the value; give it separately")
)

// flagDef is a flag that [takeFlags] knows.
type flagDef struct {
	// isSwitch tells whether the flag needs no value. It is then "true".
	isSwitch bool
	set      func(given givenFlag) error
}

// givenFlag is a flag on the command line.
type givenFlag struct {
	name, value string
	// last is the last argument of the flag: the flag, or its value if that is separate.
	last     string
	separate bool
}

// takeFlags sets the flags at the start of args and returns the arguments behind them, and whether "--" ended the
// flags. The errors of set replace those of the flag package, which show the value.
func takeFlags(defs map[string]flagDef, args []string) ([]string, bool, error) {
	fs := flag.NewFlagSet("", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var refused error
	valueEnd := 0 // the number of arguments up to the last separate value
	for name, def := range defs {
		set := func(value string) error {
			end := len(args) - fs.NArg()
			given := givenFlag{name: name, value: value, last: args[end-1], separate: args[end-1] == value}
			if given.separate {
				valueEnd = end
			}
			refused = setFlag(def, given)

			return refused
		}
		if def.isSwitch {
			fs.BoolFunc(name, "", set)
		} else {
			fs.Func(name, "", set)
		}
	}
	err := fs.Parse(args)
	switch {
	case refused != nil:
		return nil, false, refused
	case errors.Is(err, flag.ErrHelp):
		return nil, false, fmt.Errorf("parse flags: %w", err)
	case err != nil:
		// The finding and the argument, which can be a flag with a secret behind it.
		finding, arg, _ := strings.Cut(err.Error(), ": ")

		return nil, false, fmt.Errorf("%w: %s: %s", apperror.ErrInvalidFlag, finding, cli.ShownArg(arg))
	}
	end := len(args) - fs.NArg()

	return fs.Args(), end > valueEnd && args[end-1] == endOfFlags, nil
}

// setFlag sets a flag, unless its value is a flag: then the value has been forgotten, or a variable of the shell is
// empty. In --date=--dry-run it is meant as the value.
func setFlag(def flagDef, given givenFlag) error {
	if given.separate && isReserved(given.value) {
		return fmt.Errorf("%w: %w: -%s, or write --%s=<value>", apperror.ErrInvalidFlag, errNoValue, given.name, given.name)
	}

	return def.set(given)
}

// isReserved tells whether arg is a switch of any operation, a global flag, one of the guards or a request for help. It
// can have one or two dashes and a value of its own.
func isReserved(arg string, guards ...string) bool {
	name, ok := strings.CutPrefix(arg, "-")
	if !ok {
		return false
	}
	name, _, _ = strings.Cut(strings.TrimPrefix(name, "-"), "=")

	return name == "h" || name == "help" || slices.Contains(GlobalFlags(), name) || slices.Contains(guards, name) ||
		slices.ContainsFunc(switches(&cli.OperationSpec{}, &cli.Invocation{}), func(s operationSwitch) bool {
			return s.name == name
		})
}

// quotedFlag returns the first switch, global flag or guard among the words of arg, without its value, or an empty
// string. The guards are the names of the flags that only this operation has, see [cli.ParamSpec].
// Quotes, or a variable in zsh, make one argument of "1 --batch", and the flag would have no effect.
func quotedFlag(arg string, guards ...string) string {
	for word := range strings.FieldsSeq(arg) {
		if isReserved(word, guards...) {
			return strings.TrimSuffix(cli.ShownArg(word), "=")
		}
	}

	return ""
}
