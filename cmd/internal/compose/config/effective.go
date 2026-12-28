package config

import (
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config/internal"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

var (
	errUnsupportedType = errors.New("unsupported setting type")
	// errNotDefined has the text of the flag package for an unknown flag.
	errNotDefined = errors.New("flag provided but not defined")
	// errPartOfValue is the reason to refuse a value with another flag inside. The names of both flags precede it.
	errPartOfValue = errors.New("part of the value; give it separately")
)

// programCLI is the program name, used as the flag set name.
const programCLI = "ff3"

// Names of CLI commands the configuration knows. They must match the names of the commands in package cli.
const (
	helpCommand    = "help"
	commandVersion = "version"
)

// LookupEnv has the signature of [os.LookupEnv].
type LookupEnv func(key string) (string, bool)

// ReadFile has the signature of [os.ReadFile].
type ReadFile func(path string) ([]byte, error)

// Sources are the process inputs the configuration is loaded from. They are injected so that tests never touch the
// process environment or file system.
type Sources struct {
	LookupEnv LookupEnv
	ReadFile  ReadFile
}

// LoadCLI resolves the configuration of the CLI binary from args and the sources. The global flags come first, then
// the command name, then the flags of the command. Commands without settings of their own receive the remaining
// arguments unparsed; the dispatcher rejects unknown commands.
func LoadCLI(args []string, src Sources) (CLIConfig, error) {
	set := cliSet()
	if err := parse(set.FS, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return CLIConfig{
				Logging: Logging{Level: internal.DefaultLogLevel, Format: internal.DefaultCLILogFormat},
				Command: helpCommand,
			}, nil
		}

		return CLIConfig{}, err
	}
	file, err := loadFile(set.FS, src)
	if err != nil {
		return CLIConfig{}, err
	}

	l := newLayers(set, src.LookupEnv)
	var cfg CLIConfig
	get(l, &cfg.Logging.Level, file.LogLevel, internal.LogLevel())
	get(l, &cfg.Logging.Format, file.LogFormat, internal.LogFormatCLI())
	get(l, &cfg.Firefly.URL, file.URL, internal.URL())
	get(l, &cfg.Firefly.Token, file.Token, internal.Token())
	get(l, &cfg.Firefly.Timeout, file.Timeout, internal.Timeout())
	get(l, &cfg.Firefly.ReadOnly, file.ReadOnly, internal.ReadOnly())
	if err := l.err(); err != nil {
		return CLIConfig{}, err
	}

	// The error about an invalid one shows it. No valid one begins with a dash.
	cfg.Logging.Level, cfg.Logging.Format = cli.ShownArg(cfg.Logging.Level), cli.ShownArg(cfg.Logging.Format)

	rest := set.FS.Args()
	if len(rest) == 0 {
		return cfg, nil
	}
	cfg.Command, cfg.Args = rest[0], rest[1:]
	if err := loadCommandSettings(&cfg, file, src); err != nil {
		return CLIConfig{}, err
	}

	return cfg, nil
}

// loadCommandSettings resolves the settings of cfg.Command and turns a request for its help into the help command.
// Add a branch for each command with settings.
func loadCommandSettings(cfg *CLIConfig, file internal.File, src Sources) error {
	if len(cfg.Args) > 0 && isHelpFlag(cfg.Args[0]) {
		// -h or --help as the first argument of any command shows the help of that command; for the help command
		// itself it shows the general help.
		if cfg.Command == helpCommand {
			cfg.Args = nil
		} else {
			cfg.Command, cfg.Args = helpCommand, []string{cfg.Command}
		}

		return nil
	}
	if cfg.Command == commandVersion {
		return loadVersion(cfg, file, src)
	}

	return nil
}

// loadVersion parses the flags of the version command and resolves its settings. A request for help turns cfg into
// the help command for the version command.
func loadVersion(cfg *CLIConfig, file internal.File, src Sources) error {
	set := versionSet()
	if err := parse(set.FS, cfg.Args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			cfg.Command, cfg.Args = helpCommand, []string{commandVersion}

			return nil
		}

		return err
	}
	cfg.Args = set.FS.Args()

	l := newLayers(set, src.LookupEnv)
	get(l, &cfg.Version.Short, file.Version.Short, internal.VersionShort())

	return l.err()
}

// isHelpFlag is the one definition of the arguments that request help.
func isHelpFlag(arg string) bool {
	return arg == "-h" || arg == "--help" || arg == "-help"
}

func cliSet() *internal.Set {
	set := internal.NewSet(programCLI)
	internal.RegisterCLI(set)

	return set
}

// GlobalFlags returns the names of the global flags of the CLI, in the order of the help.
func GlobalFlags() []string {
	docs := cliSet().Docs()
	names := make([]string, 0, len(docs))
	for _, doc := range docs {
		names = append(names, doc.Flag)
	}

	return names
}

func versionSet() *internal.Set {
	set := internal.NewSet(commandVersion)
	internal.RegisterVersion(set)

	return set
}

// parse parses args with fs.
func parse(fs *flag.FlagSet, args []string) error {
	err := fs.Parse(args)
	if missing := missingValue(fs, args[:len(args)-len(fs.Args())]); missing != nil {
		return missing
	}
	if err != nil {
		return flagError(fs, args, err)
	}

	return nil
}

// flagError returns the error for err, with which fs has just failed to parse args. The errors that show more than the
// name of a flag are worded here, because the flag package repeats what was given, and that can be a secret.
func flagError(fs *flag.FlagSet, args []string, err error) error {
	rest := fs.Args()
	switch {
	case errors.Is(err, flag.ErrHelp):
		return fmt.Errorf("parse flags: %w", err)
	case len(rest) > 0 && fs.Parse(args[:len(args)-len(rest)]) == nil:
		// Everything before rest is valid, so its first argument failed. The flag package takes an argument off before it
		// reports any problem but a bad syntax.
		return fmt.Errorf("%w: bad flag syntax: %s", apperror.ErrInvalidFlag, cli.ShownArg(rest[0]))
	}
	// Any other failure is that of the argument in front of rest: a flag, or the value of the flag in front of it.
	last := len(args) - len(rest) - 1
	if fs.Parse(args[:last]) != nil {
		return valueError(fs, strings.TrimLeft(args[last-1], "-"), args[last])
	}
	name, value, hasValue := strings.Cut(strings.TrimLeft(args[last], "-"), "=")
	switch {
	case fs.Lookup(name) == nil:
		shown := strings.TrimSuffix(strings.TrimLeft(cli.ShownArg(args[last]), "-"), "=")

		return fmt.Errorf("%w: %w: -%s", apperror.ErrInvalidFlag, errNotDefined, shown)
	case hasValue && isSwitch(fs, name):
		return fmt.Errorf("%w: --%s: %w", apperror.ErrInvalidFlag, name, errNotBoolean)
	case hasValue:
		return valueError(fs, name, value)
	default: // the value is missing
		return fmt.Errorf("%w: %w", apperror.ErrInvalidFlag, err)
	}
}

// valueError returns the error for a value that the flag of fs called name has refused.
func valueError(fs *flag.FlagSet, name, value string) error {
	if inside := quotedFlag(value); inside != "" && !strings.HasPrefix(value, inside) {
		return fmt.Errorf("%w: --%s: the flag %s is %w", apperror.ErrInvalidFlag, name, inside, errPartOfValue)
	}

	return fmt.Errorf("%w: invalid value %q for flag -%s: %w", apperror.ErrInvalidFlag, cli.ShownArg(value), name,
		fs.Lookup(name).Value.Set(value))
}

// isSwitch tells whether fs has a flag called name that needs no value.
func isSwitch(fs *flag.FlagSet, name string) bool {
	f := fs.Lookup(name)
	if f == nil {
		return false
	}
	boolean, ok := f.Value.(interface{ IsBoolFlag() bool })

	return ok && boolean.IsBoolFlag()
}

// loadFile reads the config file named by --config or FIREFLY_CONFIG. Without a path it returns an empty file.
func loadFile(fs *flag.FlagSet, src Sources) (internal.File, error) {
	path := fs.Lookup(internal.Config().Flag).Value.String()
	if path == "" {
		path, _ = src.LookupEnv(internal.EnvConfig)
	}
	if path == "" {
		return internal.File{}, nil
	}
	data, err := src.ReadFile(path)
	if err != nil {
		return internal.File{}, fmt.Errorf("%w: %w", apperror.ErrConfigFile, err)
	}
	file, err := internal.ParseFile(data)
	if err != nil {
		return internal.File{}, fmt.Errorf("config file %s: %w", path, err)
	}

	return file, nil
}

// layers resolves settings against one parsed flag set and the environment.
type layers struct {
	fs        *flag.FlagSet
	lookupEnv LookupEnv
	set       map[string]bool
	errs      []error
}

func newLayers(set *internal.Set, lookupEnv LookupEnv) *layers {
	l := &layers{fs: set.FS, lookupEnv: lookupEnv, set: map[string]bool{}}
	set.FS.Visit(func(f *flag.Flag) { l.set[f.Name] = true })

	return l
}

func (l *layers) err() error { return errors.Join(l.errs...) }

var errFlagType = errors.New("flag value has an unexpected type")

// get sets *dst to the value of one setting. Later layers override earlier ones: the default, the config file
// value if the key is present, the environment variable if set and not empty, the flag if given on the command
// line.
func get[T internal.SettingValue](l *layers, dst, fromFile *T, setting internal.Setting[T]) {
	*dst = setting.Default
	if fromFile != nil {
		*dst = *fromFile
	}
	if raw, ok := l.lookupEnv(setting.Env); ok && raw != "" {
		var parsed T
		if err := parseEnv(raw, &parsed); err != nil {
			l.errs = append(l.errs, fmt.Errorf("%w: env %s: %w", apperror.ErrInvalidValue, setting.Env, err))
		} else {
			*dst = parsed
		}
	}
	if l.set[setting.Flag] {
		// The flag package already validated the value; it has type T because Define used the same setting.
		value, ok := l.fs.Lookup(setting.Flag).Value.(flag.Getter).Get().(T)
		if !ok {
			l.errs = append(l.errs, fmt.Errorf("%w: --%s", errFlagType, setting.Flag))

			return
		}
		*dst = value
	}
}

// parseEnv parses raw into dst, which points to a string, a bool or a [time.Duration].
func parseEnv(raw string, dst any) error {
	var err error
	switch p := dst.(type) {
	case *string:
		*p = raw
	case *bool:
		if *p, err = strconv.ParseBool(raw); err != nil {
			err = errNotBoolean // the text of strconv names its function
		}
	case *time.Duration:
		if internal.MissesUnit(raw) {
			return fmt.Errorf("%q: %w", raw, internal.ErrMissingUnit)
		}
		*p, err = time.ParseDuration(raw)
	default:
		err = fmt.Errorf("%w %T", errUnsupportedType, dst)
	}
	if err != nil {
		return fmt.Errorf("parse %q: %w", raw, err)
	}

	return nil
}
