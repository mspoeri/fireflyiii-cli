package config

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config/internal"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
)

// errParse has the text of the flag package.
var errParse = errors.New("parse error")

// programCLI is the program name in the help and in errors.
const programCLI = "ff3"

// Names of CLI commands the configuration knows. They must match the names of the commands in package cli.
const (
	helpCommand    = "help"
	commandVersion = "version"
	commandInit    = "init"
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
	Lstat     Lstat
}

// LoadCLI resolves the configuration of the CLI binary from args and the sources. The global flags come first, then
// the command name, then the flags of the command. Commands without settings of their own receive the remaining
// arguments unparsed; the dispatcher rejects unknown commands.
func LoadCLI(args []string, src Sources) (CLIConfig, error) {
	set := cliSet()
	rest, err := parseSettings(set, args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return CLIConfig{
				Logging: Logging{Level: internal.DefaultLogLevel, Format: internal.DefaultCLILogFormat},
				Command: helpCommand,
			}, nil
		}

		return CLIConfig{}, err
	}
	isInit := len(rest) > 0 && rest[0] == commandInit
	file, err := loadFile(set, src, isInit)
	if err != nil {
		return CLIConfig{}, err
	}

	l := &layers{set: set, lookupEnv: src.LookupEnv}
	var cfg CLIConfig
	get(l, &cfg.Logging.Level, file.LogLevel, internal.LogLevel())
	get(l, &cfg.Logging.Format, file.LogFormat, internal.LogFormatCLI())
	get(l, &cfg.Firefly.URL, file.URL, internal.URL())
	get(l, &cfg.Firefly.Token, file.Token, internal.Token())
	if cfg.Firefly.Token == KeychainToken {
		cfg.Firefly.Token, cfg.Firefly.TokenInKeychain = "", true
	}
	get(l, &cfg.Firefly.Timeout, file.Timeout, internal.Timeout())
	get(l, &cfg.Firefly.ReadOnly, file.ReadOnly, internal.ReadOnly())
	if err := l.err(); err != nil {
		return CLIConfig{}, err
	}

	// The error about an invalid one shows it. No valid one begins with a dash.
	cfg.Logging.Level, cfg.Logging.Format = cli.ShownArg(cfg.Logging.Level), cli.ShownArg(cfg.Logging.Format)

	if len(rest) == 0 {
		return cfg, nil
	}
	cfg.Command, cfg.Args = rest[0], rest[1:]
	if isInit {
		internal.Given(set, &cfg.Init.Path, internal.Config())
	}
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
	switch cfg.Command {
	case commandVersion:
		return loadVersion(cfg, file, src)
	case commandInit:
		return loadInit(cfg, src)
	default:
		return nil
	}
}

// loadVersion parses the flags of the version command and resolves its settings. A request for help turns cfg into
// the help command for the version command.
func loadVersion(cfg *CLIConfig, file internal.File, src Sources) error {
	set := versionSet()
	rest, err := parseSettings(set, cfg.Args)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			cfg.Command, cfg.Args = helpCommand, []string{commandVersion}

			return nil
		}

		return err
	}
	cfg.Args = rest

	l := &layers{set: set, lookupEnv: src.LookupEnv}
	get(l, &cfg.Version.Short, file.Version.Short, internal.VersionShort())

	return l.err()
}

// isHelpFlag is the one definition of the arguments that request help.
func isHelpFlag(arg string) bool {
	return arg == "-h" || arg == "--help" || arg == "-help"
}

func cliSet() *internal.Set {
	set := internal.NewSet()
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
	set := internal.NewSet()
	internal.RegisterVersion(set)

	return set
}

// parseSettings parses the flags at the start of args into set and returns the arguments behind them.
func parseSettings(set *internal.Set, args []string) ([]string, error) {
	defs := map[string]flagDef{}
	for _, doc := range set.Docs() {
		defs[doc.Flag] = flagDef{isSwitch: doc.Type == "", set: func(given givenFlag) error {
			if err := doc.Set(given.value); err != nil {
				return valueError(given, err)
			}

			return nil
		}}
	}
	rest, _, err := takeFlags(defs, args)

	return rest, err
}

// valueError returns the error for the value of a flag that is refused because of reason. It shows no more of the value
// than the name of a flag, because it can be a secret.
func valueError(given givenFlag, reason error) error {
	inside := quotedFlag(given.value)
	switch {
	case errors.Is(reason, internal.ErrNotBoolean):
		return fmt.Errorf("%w: --%s: %w", apperror.ErrInvalidFlag, given.name, reason)
	case inside != "" && !strings.HasPrefix(given.value, inside):
		return fmt.Errorf("%w: --%s: the flag %s is %w", apperror.ErrInvalidFlag, given.name, inside, errPartOfValue)
	case !errors.Is(reason, internal.ErrMissingUnit):
		reason = errParse // the text of the time package repeats the value
	default: // the reason has no value
	}

	return fmt.Errorf("%w: invalid value %q for flag -%s: %w", apperror.ErrInvalidFlag, cli.ShownArg(given.value),
		given.name, reason)
}

// loadFile reads the config file. It returns an empty one if there is none to read. A file that is named must exist,
// unless mayMiss is set for the command that creates it.
func loadFile(set *internal.Set, src Sources, mayMiss bool) (internal.File, error) {
	var byFlag string
	internal.Given(set, &byFlag, internal.Config())
	path, err := filePath(byFlag, src)
	if err != nil || path == "" {
		return internal.File{}, err
	}
	data, err := src.ReadFile(path)
	if mayMiss && errors.Is(err, fs.ErrNotExist) {
		return internal.File{}, nil
	}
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
	set       *internal.Set
	lookupEnv LookupEnv
	errs      []error
}

func (l *layers) err() error { return errors.Join(l.errs...) }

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
		if err := internal.Parse(raw, &parsed); err != nil {
			l.errs = append(l.errs, fmt.Errorf("%w: env %s: %w", apperror.ErrInvalidValue, setting.Env, envError(raw, err)))
		} else {
			*dst = parsed
		}
	}
	internal.Given(l.set, dst, setting)
}

// envError adds the value of an environment variable to the reason to refuse it.
func envError(raw string, err error) error {
	if errors.Is(err, internal.ErrMissingUnit) {
		return fmt.Errorf("%q: %w", raw, err)
	}

	return fmt.Errorf("parse %q: %w", raw, err)
}
