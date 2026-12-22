package config

import (
	"errors"
	"flag"
	"fmt"
	"strconv"
	"time"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config/internal"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

var errUnsupportedType = errors.New("unsupported setting type")

// Program names, used as flag set names and in the usage output.
const (
	programServer = "server"
	programCLI    = "firefly"
)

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

// LoadServer resolves the configuration of the server binary from args and the sources. The server takes no
// positional arguments. It returns an error wrapping [flag.ErrHelp] when -h or --help was given.
func LoadServer(args []string, src Sources) (ServerConfig, error) {
	set := serverSet()
	if err := parse(set.FS, args); err != nil {
		return ServerConfig{}, err
	}
	if set.FS.NArg() > 0 {
		return ServerConfig{}, fmt.Errorf("%w: unexpected arguments %q", apperror.ErrUsage, set.FS.Args())
	}
	file, err := loadFile(set.FS, src)
	if err != nil {
		return ServerConfig{}, err
	}

	l := newLayers(set, src.LookupEnv)
	var cfg ServerConfig
	get(l, &cfg.Logging.Level, file.LogLevel, internal.LogLevel())
	get(l, &cfg.Logging.Format, file.LogFormat, internal.LogFormatServer())
	srv := &cfg.Server
	get(l, &srv.APIAddr, file.APIAddr, internal.APIAddr())
	get(l, &srv.InternalAddr, file.InternalAddr, internal.AddrInternal())
	get(l, &srv.ReadHeaderTimeout, file.ReadHeaderTimeout, internal.ReadHeaderTimeout())
	get(l, &srv.ReadTimeout, file.ReadTimeout, internal.ReadTimeout())
	get(l, &srv.WriteTimeout, file.WriteTimeout, internal.WriteTimeout())
	get(l, &srv.InternalWriteTimeout, file.InternalWriteTimeout, internal.WriteTimeoutInternal())
	get(l, &srv.IdleTimeout, file.IdleTimeout, internal.IdleTimeout())
	get(l, &srv.ShutdownDelay, file.ShutdownDelay, internal.ShutdownDelay())
	get(l, &srv.ShutdownTimeout, file.ShutdownTimeout, internal.ShutdownTimeout())
	if err := l.err(); err != nil {
		return ServerConfig{}, err
	}

	return cfg, nil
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
	if err := l.err(); err != nil {
		return CLIConfig{}, err
	}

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

func serverSet() *internal.Set {
	set := internal.NewSet(programServer)
	internal.RegisterServer(set)

	return set
}

func cliSet() *internal.Set {
	set := internal.NewSet(programCLI)
	internal.RegisterCLI(set)

	return set
}

func versionSet() *internal.Set {
	set := internal.NewSet(commandVersion)
	internal.RegisterVersion(set)

	return set
}

func parse(fs *flag.FlagSet, args []string) error {
	err := fs.Parse(args)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, flag.ErrHelp):
		return fmt.Errorf("parse flags: %w", err)
	default:
		return fmt.Errorf("%w: %w", apperror.ErrInvalidFlag, err)
	}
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
		*p, err = strconv.ParseBool(raw)
	case *time.Duration:
		*p, err = time.ParseDuration(raw)
	default:
		err = fmt.Errorf("%w %T", errUnsupportedType, dst)
	}
	if err != nil {
		return fmt.Errorf("parse %q: %w", raw, err)
	}

	return nil
}
