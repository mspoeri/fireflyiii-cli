//go:build unit

package config_test

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config/internal"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

const (
	flagConfig = "--config"
	appPath    = "/app.yaml"
)

type inputs struct {
	args  []string
	vars  map[string]string
	files map[string]string
}

func (in inputs) sources(t *testing.T) config.Sources {
	t.Helper()

	return config.Sources{
		LookupEnv: func(key string) (string, bool) {
			v, ok := in.vars[key]

			return v, ok
		},
		ReadFile: func(path string) ([]byte, error) {
			content, ok := in.files[path]
			if !ok {
				return nil, &fs.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
			}

			return []byte(content), nil
		},
	}
}

type CLISuite struct {
	suite.Suite
}

func (s *CLISuite) load(in inputs) (config.CLIConfig, error) {
	s.T().Helper()

	return config.LoadCLI(in.args, in.sources(s.T()))
}

func (s *CLISuite) TestDefaults() {
	cfg, err := s.load(inputs{args: []string{"version"}})

	s.Require().NoError(err)
	s.Equal(config.CLIConfig{
		Logging: config.Logging{Level: "info", Format: "text"},
		Firefly: config.Firefly{Timeout: 30 * time.Second},
		Command: "version",
		Args:    []string{},
		Version: config.Version{Short: false},
	}, cfg)
}

func (s *CLISuite) TestGlobalSettings() {
	s.Run("config file path from environment", func() {
		cfg, err := s.load(inputs{
			args: []string{"version"}, vars: map[string]string{internal.EnvConfig: appPath},
			files: map[string]string{appPath: "log-level: warn\n"},
		})

		s.Require().NoError(err)
		s.Equal("warn", cfg.Logging.Level)
	})

	s.Run("the flag turns off a read-only mode of the environment", func() {
		vars := map[string]string{internal.EnvReadOnly: "true"}

		cfg, err := s.load(inputs{args: []string{"--read-only=false", "version"}, vars: vars})

		s.Require().NoError(err)
		s.False(cfg.Firefly.ReadOnly)
	})

	s.Run("invalid environment value", func() {
		_, err := s.load(inputs{args: []string{"version"}, vars: map[string]string{internal.EnvVersionShort: "maybe"}})

		s.Require().ErrorIs(err, apperror.ErrInvalidValue)
		s.Require().EqualError(err, `invalid value: env FIREFLY_VERSION_SHORT: parse "maybe": expected true or false`)
	})

	s.Run("global flag after the command name belongs to the command", func() {
		_, err := s.load(inputs{args: []string{"version", "--log-level", "debug"}})

		s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
	})
}

func (s *CLISuite) TestZeroDuration() {
	for name, in := range map[string]inputs{
		"flag":        {args: []string{"--timeout", "0", "version"}},
		"environment": {args: []string{"version"}, vars: map[string]string{internal.EnvTimeout: "0"}},
		"file": {
			args: []string{flagConfig, appPath, "version"}, files: map[string]string{appPath: "timeout: 0\n"},
		},
		"file, as a string": {
			args: []string{flagConfig, appPath, "version"}, files: map[string]string{appPath: "timeout: \"0\"\n"},
		},
	} {
		s.Run("a bare 0 needs no unit: "+name, func() {
			cfg, err := s.load(in)

			s.Require().NoError(err)
			s.Zero(cfg.Firefly.Timeout)
		})
	}
}

func (s *CLISuite) TestPrecedence() {
	files := map[string]string{appPath: "log-level: warn\nversion:\n  short: true\n"}
	cfgArgs := []string{flagConfig, appPath}

	s.Run("file overrides defaults", func() {
		cfg, err := s.load(inputs{args: append(cfgArgs, "version"), files: files})

		s.Require().NoError(err)
		s.Equal("warn", cfg.Logging.Level)
		s.True(cfg.Version.Short)
		s.Equal(internal.DefaultCLILogFormat, cfg.Logging.Format, "settings absent from the file keep their default")
	})

	s.Run("environment overrides file", func() {
		vars := map[string]string{internal.EnvLogLevel: "error", internal.EnvVersionShort: "false"}

		cfg, err := s.load(inputs{args: append(cfgArgs, "version"), files: files, vars: vars})

		s.Require().NoError(err)
		s.Equal("error", cfg.Logging.Level)
		s.False(cfg.Version.Short)
	})

	s.Run("flags override environment and file", func() {
		vars := map[string]string{internal.EnvLogLevel: "error", internal.EnvLogFormat: "json"}
		args := slices.Concat([]string{"--log-level", "debug"}, cfgArgs, []string{"version"})

		cfg, err := s.load(inputs{args: args, files: files, vars: vars})

		s.Require().NoError(err)
		s.Equal("debug", cfg.Logging.Level)
		s.Equal("json", cfg.Logging.Format)
	})

	s.Run("a flag set to its default value still overrides", func() {
		vars := map[string]string{internal.EnvLogLevel: "error"}

		cfg, err := s.load(inputs{args: []string{"--log-level", internal.DefaultLogLevel, "version"}, vars: vars})

		s.Require().NoError(err)
		s.Equal(internal.DefaultLogLevel, cfg.Logging.Level)
	})

	s.Run("empty environment variable counts as unset", func() {
		cfg, err := s.load(inputs{args: []string{"version"}, vars: map[string]string{internal.EnvLogLevel: ""}})

		s.Require().NoError(err)
		s.Equal(internal.DefaultLogLevel, cfg.Logging.Level)
	})
}

func (s *CLISuite) TestConfigFileLocation() {
	files := map[string]string{
		"/flag.yaml": "log-level: warn\n",
		"/env.yaml":  "log-level: error\n",
	}

	s.Run("flag path wins over environment path", func() {
		cfg, err := s.load(inputs{
			args: []string{"--config=/flag.yaml", "version"}, vars: map[string]string{internal.EnvConfig: "/env.yaml"},
			files: files,
		})

		s.Require().NoError(err)
		s.Equal("warn", cfg.Logging.Level)
	})

	s.Run("no path and no home directory reads no file", func() {
		sources := config.Sources{
			LookupEnv: func(string) (string, bool) { return "", false },
			ReadFile: func(path string) ([]byte, error) {
				s.Failf("unexpected read", "path %s", path)

				return nil, errors.New("unexpected read")
			},
		}

		_, err := config.LoadCLI([]string{"version"}, sources)

		s.Require().NoError(err)
	})

	s.Run("missing file named by flag", func() {
		_, err := s.load(inputs{args: []string{flagConfig, "/missing.yaml", "version"}, files: files})

		s.Require().ErrorIs(err, apperror.ErrConfigFile)
		s.Require().ErrorIs(err, fs.ErrNotExist)
	})

	s.Run("missing file named by environment", func() {
		_, err := s.load(inputs{args: []string{"version"}, vars: map[string]string{internal.EnvConfig: "/missing.yaml"}})

		s.Require().ErrorIs(err, apperror.ErrConfigFile)
	})

	s.Run("empty file is valid", func() {
		_, err := s.load(inputs{args: []string{flagConfig, appPath, "version"}, files: map[string]string{appPath: ""}})

		s.Require().NoError(err)
	})
}

func (s *CLISuite) TestInvalidInput() {
	fromFile := func(content string) error {
		s.T().Helper()
		_, err := s.load(inputs{
			args: []string{flagConfig, appPath, "version"}, files: map[string]string{appPath: content},
		})

		return err
	}

	s.Run("unknown file key names the file", func() {
		err := fromFile("nope: 1\n")

		s.Require().ErrorIs(err, apperror.ErrUnknownKey)
		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Contains(err.Error(), appPath)
	})

	s.Run("unknown flag is a usage error", func() {
		_, err := s.load(inputs{args: []string{"--nope"}})

		s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
		s.Require().ErrorIs(err, apperror.ErrUsage)
	})

	s.Run("a duration without a unit asks for one, whatever its source", func() {
		const reason = ": missing unit; give a unit, for example 30s or 2m"
		for _, value := range []string{"5", "1m30"} {
			_, err := s.load(inputs{args: []string{"--timeout", value, "version"}})
			s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
			s.Require().EqualError(err, `invalid flag: invalid value "`+value+`" for flag -timeout`+reason)

			_, err = s.load(inputs{args: []string{"version"}, vars: map[string]string{internal.EnvTimeout: value}})
			s.Require().ErrorIs(err, apperror.ErrInvalidValue)
			s.Require().EqualError(err, `invalid value: env FIREFLY_TIMEOUT: "`+value+`"`+reason)

			err = fromFile("timeout: " + value + "\n")
			s.Require().ErrorIs(err, apperror.ErrInvalidValue)
			s.Require().EqualError(err, "config file "+appPath+`: invalid value: timeout: "`+value+`"`+reason)
		}
	})

	s.Run("any other invalid duration keeps its text", func() {
		_, err := s.load(inputs{args: []string{"--timeout", "abc", "version"}})
		s.Require().EqualError(err, `invalid flag: invalid value "abc" for flag -timeout: parse error`)

		_, err = s.load(inputs{args: []string{"version"}, vars: map[string]string{internal.EnvTimeout: "abc"}})
		s.Require().EqualError(err,
			`invalid value: env FIREFLY_TIMEOUT: parse "abc": time: invalid duration "abc"`)

		s.Require().EqualError(fromFile("log-level: info\ntimeout: abc\n"), "config file "+appPath+
			": invalid value: line 2: cannot unmarshal !!str `abc` into time.Duration")
	})

	s.Run("flag value of the wrong type", func() {
		_, err := s.load(inputs{args: []string{"version", "--short=maybe"}})

		s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
	})
}

// TestEverySettingThroughEverySource checks the wiring of each CLI setting: flag, environment variable and YAML key
// each change exactly the field the setting belongs to.
func (s *CLISuite) TestEverySettingThroughEverySource() {
	type cliCase struct {
		key  string // YAML path
		raw  string
		get  func(config.CLIConfig) any
		want any
	}
	global := map[string]cliCase{
		"log-level":  {"log-level", "debug", func(c config.CLIConfig) any { return c.Logging.Level }, "debug"},
		"log-format": {"log-format", "json", func(c config.CLIConfig) any { return c.Logging.Format }, "json"},
		"url":        {"url", "http://f.test", func(c config.CLIConfig) any { return c.Firefly.URL }, "http://f.test"},
		"token":      {"token", "secret", func(c config.CLIConfig) any { return c.Firefly.Token }, "secret"},
		"timeout":    {"timeout", "5s", func(c config.CLIConfig) any { return c.Firefly.Timeout }, 5 * time.Second},
		"read-only":  {"read-only", "true", func(c config.CLIConfig) any { return c.Firefly.ReadOnly }, true},
	}
	command := map[string]cliCase{
		"short": {"version:\n  short", "true", func(c config.CLIConfig) any { return c.Version.Short }, true},
	}
	commandName := []string{"version"}

	// check runs every setting of register through all sources. Global flags precede the command name, command
	// flags follow it.
	check := func(register func(*internal.Set), cases map[string]cliCase, flagsFirst bool) {
		set := internal.NewSet()
		register(set)
		for _, setting := range set.Docs() {
			if setting.Flag == internal.Config().Flag {
				continue
			}
			c, ok := cases[setting.Flag]
			s.Require().True(ok, "no wiring case for setting %s", setting.Flag)
			defaults, err := s.load(inputs{args: commandName})
			s.Require().NoError(err)
			s.NotEqual(c.want, c.get(defaults), "case for %s must differ from the default", setting.Flag)

			flagArg := []string{"--" + setting.Flag + "=" + c.raw}
			byFlag := slices.Concat(commandName, flagArg)
			if flagsFirst {
				byFlag = slices.Concat(flagArg, commandName)
			}
			s.Run(setting.Flag+" by flag", func() {
				cfg, err := s.load(inputs{args: byFlag})

				s.Require().NoError(err)
				s.Equal(c.want, c.get(cfg))
			})
			s.Run(setting.Flag+" by environment", func() {
				cfg, err := s.load(inputs{args: commandName, vars: map[string]string{setting.Env: c.raw}})

				s.Require().NoError(err)
				s.Equal(c.want, c.get(cfg))
			})
			s.Run(setting.Flag+" by file", func() {
				cfg, err := s.load(inputs{
					args:  append([]string{flagConfig, appPath}, commandName...),
					files: map[string]string{appPath: c.key + ": " + c.raw + "\n"},
				})

				s.Require().NoError(err)
				s.Equal(c.want, c.get(cfg))
			})
		}
	}
	check(internal.RegisterCLI, global, true)
	check(internal.RegisterVersion, command, false)
}

func (s *CLISuite) TestVersionSettings() {
	s.Run("unknown command flag", func() {
		_, err := s.load(inputs{args: []string{"version", "--nope"}})

		s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
	})

	s.Run("arguments after the flags stay with the command", func() {
		cfg, err := s.load(inputs{args: []string{"version", "--short", "a", "b"}})

		s.Require().NoError(err)
		s.Equal([]string{"a", "b"}, cfg.Args)
	})
}

func (s *CLISuite) TestBadFlagSyntax() {
	for name, in := range map[string]struct {
		args []string
		want string
	}{
		"before the command":       {[]string{"---token=a", "version"}, "bad flag syntax: ---token="},
		"after a valid flag":       {[]string{"--url", "b", "---token=a", "version"}, "bad flag syntax: ---token="},
		"after the command":        {[]string{"version", "--short", "---token=a"}, "bad flag syntax: ---token="},
		"without a name":           {[]string{"--=a", "version"}, "bad flag syntax: --="},
		"without a value":          {[]string{"---token", "version"}, "bad flag syntax: ---token"},
		"behind an undefined flag": {[]string{"--nope", "---token=a"}, "flag provided but not defined: -nope"},
		"a value behind a space":   {[]string{"--token SECRET", "version"}, "flag provided but not defined: -token"},
		"a value behind a tab":     {[]string{"version", "-token\tSECRET"}, "flag provided but not defined: -token"},
		"a switch in front of it":  {[]string{"--read-only --token=SECRET"}, "flag provided but not defined: -read-only"},
		"a line break":             {[]string{"---token\nSECRET"}, "bad flag syntax: ---token"},
		"in the value of a flag": {
			[]string{"--timeout", "30s --token SECRET"}, "--timeout: the flag --token is part of the value; give it separately",
		},
		"at the start of the value of a flag": {
			[]string{"--timeout", "--token SECRET", "accounts"}, `invalid value "--token" for flag -timeout: parse error`,
		},
		"at the start of the value behind =": {
			[]string{"--timeout=--token SECRET"}, `invalid value "--token" for flag -timeout: parse error`,
		},
		"a misspelled flag as the value": {
			[]string{"--timeout", "--tokn=SECRET"}, `invalid value "--tokn=" for flag -timeout: parse error`,
		},
		"in the value behind =": {
			[]string{"--timeout=30s\t-token=SECRET"}, "--timeout: the flag -token is part of the value; give it separately",
		},
		"a value with a dash": {
			[]string{"--timeout", "-x"}, `invalid value "-x" for flag -timeout: parse error`,
		},
		"behind an invalid value": {[]string{"version", "--short=x=y", "---token=a"}, "--short: expected true or false"},
	} {
		s.Run(name, func() {
			_, err := s.load(inputs{args: in.args})

			s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
			s.Require().EqualError(err, "invalid flag: "+in.want)
		})
	}

	s.Run("the name of a flag is no value", func() {
		for _, args := range [][]string{
			{"--url", "--token", "SECRET", "version"},
			{"--read-only", "--url", "-dry-run", "SECRET"},
			{"--url", "--read-only", "SECRET"},
			{"--log-level", "info", "--url", "--batch", "---token=SECRET"},
			{"--url", "--token=SECRET", "version"},
			{"--url", "--help"},
		} {
			_, err := s.load(inputs{args: args})

			s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
			s.Require().EqualError(err, "invalid flag: flag needs an argument: -url, or write --url=<value>")
		}
	})

	s.Run("a log level that looks like a flag is kept without its value, because the error shows it", func() {
		args := []string{"--log-level", "--tokn=SECRET", "--log-format", "--token SECRET", "version"}
		cfg, err := s.load(inputs{args: args})

		s.Require().NoError(err)
		s.Equal("--tokn=", cfg.Logging.Level)
		s.Equal("--token", cfg.Logging.Format)
	})

	s.Run("the value of a switch is not shown", func() {
		for _, name := range []string{"--read-only", "-read-only"} {
			_, err := s.load(inputs{args: []string{"--url", "a", name + "=SECRET", "version"}})

			s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
			s.Require().EqualError(err, "invalid flag: --read-only: expected true or false")
		}
	})

	s.Run("a value that looks like one", func() {
		cfg, err := s.load(inputs{
			args:  []string{flagConfig, "---x", "version"},
			files: map[string]string{"---x": "log-level: debug\n"},
		})

		s.Require().NoError(err)
		s.Equal("debug", cfg.Logging.Level)
	})

	s.Run("behind --help", func() {
		cfg, err := s.load(inputs{args: []string{"--help", "---token=a"}})

		s.Require().NoError(err)
		s.Equal("help", cfg.Command)
	})
}

func (s *CLISuite) TestCommandSelection() {
	s.Run("no command", func() {
		cfg, err := s.load(inputs{})

		s.Require().NoError(err)
		s.Empty(cfg.Command)
	})

	s.Run("commands without settings receive their arguments unparsed", func() {
		cfg, err := s.load(inputs{args: []string{"--log-level", "debug", "help", "--x", "y"}})

		s.Require().NoError(err)
		s.Equal("help", cfg.Command)
		s.Equal([]string{"--x", "y"}, cfg.Args)
		s.Equal("debug", cfg.Logging.Level)
	})

	s.Run("unknown commands pass through for the dispatcher to reject", func() {
		cfg, err := s.load(inputs{args: []string{"nope", "a"}})

		s.Require().NoError(err)
		s.Equal("nope", cfg.Command)
		s.Equal([]string{"a"}, cfg.Args)
	})

	s.Run("global help becomes the help command", func() {
		cfg, err := s.load(inputs{args: []string{"-h"}})

		s.Require().NoError(err)
		s.Equal("help", cfg.Command)
		s.Empty(cfg.Args)
		s.Equal(config.Logging{Level: "info", Format: "text"}, cfg.Logging, "usable logging despite the early exit")
	})

	s.Run("-h and --help as the first argument of a command without settings show its help", func() {
		for _, helpFlag := range []string{"-h", "--help", "-help"} {
			cfg, err := s.load(inputs{args: []string{"--log-level", "debug", "other", helpFlag, "x"}})

			s.Require().NoError(err, helpFlag)
			s.Equal("help", cfg.Command)
			s.Equal([]string{"other"}, cfg.Args)
			s.Equal("debug", cfg.Logging.Level)
		}
	})

	s.Run("-h later in the arguments of a command is an ordinary argument", func() {
		cfg, err := s.load(inputs{args: []string{"other", "a.txt", "-h"}})

		s.Require().NoError(err)
		s.Equal("other", cfg.Command)
		s.Equal([]string{"a.txt", "-h"}, cfg.Args)
	})

	s.Run("a help flag after the help command shows the general help", func() {
		for _, helpFlag := range []string{"-h", "--help", "-help"} {
			cfg, err := s.load(inputs{args: []string{"help", helpFlag}})

			s.Require().NoError(err, helpFlag)
			s.Equal("help", cfg.Command)
			s.Empty(cfg.Args)
		}
	})

	s.Run("command help becomes help for that command", func() {
		cfg, err := s.load(inputs{args: []string{"version", "-h"}})

		s.Require().NoError(err)
		s.Equal("help", cfg.Command)
		s.Equal([]string{"version"}, cfg.Args)
	})
}

type UsageSuite struct {
	suite.Suite
}

func (s *UsageSuite) TestCLIUsage() {
	s.Run("global flags", func() {
		var out bytes.Buffer

		config.CLIUsage(nil)(&out, "", "")

		s.Contains(out.String(), "Global flags:")
		s.Contains(out.String(), "--config string\n        path to the YAML config file; without it, ff3 reads ff3.yaml in "+
			"$XDG_CONFIG_HOME or ~/.config, if there is one [env FIREFLY_CONFIG]\n")
		s.Contains(out.String(), "--log-format string\n        log format: json or text (default text)")
		s.Regexp(`(?m)^  --read-only\n        .*\[env FIREFLY_READ_ONLY\]$`, out.String())
		s.NotContains(out.String(), "--short")
	})

	s.Run("command flags", func() {
		var out bytes.Buffer

		config.CLIUsage(nil)(&out, "version", "")

		s.Contains(out.String(), "Flags:")
		s.Contains(out.String(),
			"--short\n        print only the version number (default false) [env FIREFLY_VERSION_SHORT]\n")
	})

	s.Run("command without flags prints nothing", func() {
		var out bytes.Buffer

		config.CLIUsage(nil)(&out, "help", "")

		s.Empty(out.String())
	})
}

// realFiles returns the sources of a process with the variables vars, which reads real files.
func realFiles(vars map[string]string) config.Sources {
	return config.Sources{
		LookupEnv: func(key string) (string, bool) {
			v, ok := vars[key]

			return v, ok
		},
		ReadFile: os.ReadFile,
		Lstat:    os.Lstat,
	}
}

// writeFile writes a config file with the log level into dir, which is created if it is missing, and returns its path.
func (s *CLISuite) writeFile(dir, level string) string {
	s.T().Helper()
	s.Require().NoError(os.MkdirAll(dir, 0o700))
	path := filepath.Join(dir, "ff3.yaml")
	s.Require().NoError(os.WriteFile(path, []byte("log-level: "+level+"\n"), 0o600))

	return path
}

func (s *CLISuite) TestDefaultFile() {
	home, xdg := s.T().TempDir(), s.T().TempDir()
	s.writeFile(filepath.Join(home, ".config"), "warn")
	s.writeFile(xdg, "error")
	named := s.writeFile(s.T().TempDir(), "debug")

	for name, in := range map[string]struct {
		args []string
		vars map[string]string
		want string
	}{
		"in ~/.config": {vars: map[string]string{"HOME": home}, want: "warn"},
		"in XDG_CONFIG_HOME, which wins over HOME": {
			vars: map[string]string{"HOME": home, "XDG_CONFIG_HOME": xdg}, want: "error",
		},
		"in ~/.config if XDG_CONFIG_HOME is relative": {
			vars: map[string]string{"HOME": home, "XDG_CONFIG_HOME": "."}, want: "warn",
		},
		"in ~/.config if XDG_CONFIG_HOME is empty": {
			vars: map[string]string{"HOME": home, "XDG_CONFIG_HOME": ""}, want: "warn",
		},
		"not in ~/.config if XDG_CONFIG_HOME has none": {
			vars: map[string]string{"HOME": home, "XDG_CONFIG_HOME": s.T().TempDir()}, want: "info",
		},
		"not read if FIREFLY_CONFIG names another": {
			vars: map[string]string{"HOME": home, "FIREFLY_CONFIG": named}, want: "debug",
		},
		"not read if --config names another": {
			args: []string{flagConfig, named}, vars: map[string]string{"HOME": home}, want: "debug",
		},
		"turned off with an empty file": {
			args: []string{flagConfig, os.DevNull}, vars: map[string]string{"HOME": home}, want: "info",
		},
		"loses against a variable": {
			vars: map[string]string{"HOME": home, "FIREFLY_LOG_LEVEL": "debug"}, want: "debug",
		},
	} {
		s.Run(name, func() {
			cfg, err := config.LoadCLI(append(in.args, "version"), realFiles(in.vars))

			s.Require().NoError(err)
			s.Equal(in.want, cfg.Logging.Level)
		})
	}
}

func (s *CLISuite) TestNoDefaultFile() {
	home := s.T().TempDir()
	s.Require().NoError(os.WriteFile(filepath.Join(home, "file"), nil, 0o600))

	for name, dir := range map[string]string{
		"without a home directory":          "",
		"with a relative home directory":    ".",
		"with a missing home directory":     filepath.Join(home, "missing"),
		"without a file":                    home,
		"if the home directory is a file":   filepath.Join(home, "file"),
		"if the home directory is a device": os.DevNull,
		"with a home directory for daemons": "/nonexistent",
	} {
		s.Run(name, func() {
			_, err := config.LoadCLI([]string{"version"}, realFiles(map[string]string{"HOME": dir}))

			s.Require().NoError(err)
		})
	}

	s.Run("if the access is denied", func() {
		sources := realFiles(map[string]string{"HOME": home})
		sources.Lstat = func(path string) (fs.FileInfo, error) {
			return nil, &fs.PathError{Op: "lstat", Path: path, Err: syscall.EACCES}
		}

		_, err := config.LoadCLI([]string{"version"}, sources)

		s.Require().NoError(err)
	})
}

// TestUnreadableDefaultFile covers a file that is there: it can turn on the read-only mode, so it is never skipped.
func (s *CLISuite) TestUnreadableDefaultFile() {
	link := func(target string) string {
		s.T().Helper()
		dir := s.T().TempDir()
		s.Require().NoError(os.Symlink(target, filepath.Join(dir, "ff3.yaml")))

		return dir
	}
	directory := s.T().TempDir()
	s.Require().NoError(os.Mkdir(filepath.Join(directory, "ff3.yaml"), 0o700))
	unknownKey := s.T().TempDir()
	s.Require().NoError(os.WriteFile(filepath.Join(unknownKey, "ff3.yaml"), []byte("nope: 1\n"), 0o600))
	loop := s.T().TempDir()
	s.Require().NoError(os.Symlink("loop", filepath.Join(loop, "loop")))

	for name, dir := range map[string]string{
		"a link that leads nowhere":  link("missing"),
		"a link to itself":           link("ff3.yaml"),
		"a directory":                directory,
		"a file with an unknown key": unknownKey,
		"a loop above it":            filepath.Join(loop, "loop"),
	} {
		s.Run(name, func() {
			_, err := config.LoadCLI([]string{"version"}, realFiles(map[string]string{"XDG_CONFIG_HOME": dir}))

			s.Require().ErrorIs(err, apperror.ErrConfigFile)
			s.Contains(err.Error(), filepath.Join(dir, "ff3.yaml"))
		})
	}

	s.Run("a file without the permission to read it", func() {
		dir := s.T().TempDir()
		s.writeFile(dir, "warn")
		sources := realFiles(map[string]string{"XDG_CONFIG_HOME": dir})
		sources.ReadFile = func(path string) ([]byte, error) {
			return nil, &fs.PathError{Op: "open", Path: path, Err: syscall.EACCES}
		}

		_, err := config.LoadCLI([]string{"version"}, sources)

		s.Require().ErrorIs(err, apperror.ErrConfigFile)
	})
}

func TestConfig(t *testing.T) {
	suite.Run(t, new(CLISuite))
	suite.Run(t, new(UsageSuite))
}
