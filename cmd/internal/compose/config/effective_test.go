//go:build unit

package config_test

import (
	"bytes"
	"errors"
	"flag"
	"io/fs"
	"slices"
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

type ServerSuite struct {
	suite.Suite
}

func (s *ServerSuite) load(in inputs) (config.ServerConfig, error) {
	s.T().Helper()

	return config.LoadServer(in.args, in.sources(s.T()))
}

func (s *ServerSuite) TestDefaults() {
	cfg, err := s.load(inputs{})

	s.Require().NoError(err)
	s.Equal(config.ServerConfig{
		Logging: config.Logging{Level: "info", Format: "json"},
		Server: config.Server{
			APIAddr:              ":8080",
			InternalAddr:         ":9090",
			ReadHeaderTimeout:    5 * time.Second,
			ReadTimeout:          15 * time.Second,
			WriteTimeout:         30 * time.Second,
			InternalWriteTimeout: 2 * time.Minute,
			IdleTimeout:          2 * time.Minute,
			ShutdownDelay:        0,
			ShutdownTimeout:      30 * time.Second,
		},
	}, cfg)
}

// serverCase describes how one server setting is set in each source and where it ends up.
type serverCase struct {
	key  string // YAML key
	raw  string // value as written in the sources
	get  func(config.ServerConfig) any
	want any
}

func serverCases() map[string]serverCase {
	return map[string]serverCase{
		internal.LogLevel().Flag: {
			"log-level", "debug", func(c config.ServerConfig) any { return c.Logging.Level }, "debug",
		},
		internal.LogFormatServer().Flag: {
			"log-format", "text", func(c config.ServerConfig) any { return c.Logging.Format }, "text",
		},
		internal.APIAddr().Flag: {
			"api-addr", "127.0.0.1:1", func(c config.ServerConfig) any { return c.Server.APIAddr }, "127.0.0.1:1",
		},
		internal.AddrInternal().Flag: {
			"internal-addr", "127.0.0.1:2", func(c config.ServerConfig) any { return c.Server.InternalAddr }, "127.0.0.1:2",
		},
		internal.ReadHeaderTimeout().Flag: {
			"read-header-timeout", "1s", func(c config.ServerConfig) any { return c.Server.ReadHeaderTimeout }, time.Second,
		},
		internal.ReadTimeout().Flag: {
			"read-timeout", "2s", func(c config.ServerConfig) any { return c.Server.ReadTimeout }, 2 * time.Second,
		},
		internal.WriteTimeout().Flag: {
			"write-timeout", "3s", func(c config.ServerConfig) any { return c.Server.WriteTimeout }, 3 * time.Second,
		},
		internal.WriteTimeoutInternal().Flag: {
			"internal-write-timeout", "4s",
			func(c config.ServerConfig) any { return c.Server.InternalWriteTimeout }, 4 * time.Second,
		},
		internal.IdleTimeout().Flag: {
			"idle-timeout", "5s", func(c config.ServerConfig) any { return c.Server.IdleTimeout }, 5 * time.Second,
		},
		internal.ShutdownDelay().Flag: {
			"shutdown-delay", "6s", func(c config.ServerConfig) any { return c.Server.ShutdownDelay }, 6 * time.Second,
		},
		internal.ShutdownTimeout().Flag: {
			"shutdown-timeout", "7s", func(c config.ServerConfig) any { return c.Server.ShutdownTimeout }, 7 * time.Second,
		},
	}
}

// TestEverySettingThroughEverySource checks the wiring of each server setting: flag, environment variable and YAML
// key each change exactly the field the setting belongs to.
func (s *ServerSuite) TestEverySettingThroughEverySource() {
	cases := serverCases()
	defaults, err := s.load(inputs{})
	s.Require().NoError(err)

	set := internal.NewSet("test")
	internal.RegisterServer(set)
	for _, setting := range set.Docs() {
		if setting.Flag == internal.Config().Flag {
			continue
		}
		c, ok := cases[setting.Flag]
		s.Require().True(ok, "no wiring case for setting %s", setting.Flag)
		s.NotEqual(c.want, c.get(defaults), "case for %s must differ from the default", setting.Flag)

		s.Run(setting.Flag+" by flag", func() {
			cfg, err := s.load(inputs{args: []string{"--" + setting.Flag + "=" + c.raw}})

			s.Require().NoError(err)
			s.Equal(c.want, c.get(cfg))
		})
		s.Run(setting.Flag+" by environment", func() {
			cfg, err := s.load(inputs{vars: map[string]string{setting.Env: c.raw}})

			s.Require().NoError(err)
			s.Equal(c.want, c.get(cfg))
		})
		s.Run(setting.Flag+" by file", func() {
			cfg, err := s.load(inputs{
				args:  []string{flagConfig, appPath},
				files: map[string]string{appPath: c.key + ": " + c.raw + "\n"},
			})

			s.Require().NoError(err)
			s.Equal(c.want, c.get(cfg))
		})
	}
}

func (s *ServerSuite) TestPrecedence() {
	files := map[string]string{appPath: "api-addr: file\ninternal-addr: file\nread-timeout: 1s\nlog-level: warn\n"}
	cfgArgs := []string{flagConfig, appPath}

	s.Run("file overrides defaults", func() {
		cfg, err := s.load(inputs{args: cfgArgs, files: files})

		s.Require().NoError(err)
		s.Equal("file", cfg.Server.APIAddr)
		s.Equal(time.Second, cfg.Server.ReadTimeout)
		s.Equal("warn", cfg.Logging.Level)
		s.Equal(30*time.Second, cfg.Server.WriteTimeout, "settings absent from the file keep their default")
	})

	s.Run("environment overrides file", func() {
		vars := map[string]string{internal.EnvAPIAddr: "env", internal.EnvReadTimeout: "2s"}

		cfg, err := s.load(inputs{args: cfgArgs, files: files, vars: vars})

		s.Require().NoError(err)
		s.Equal("env", cfg.Server.APIAddr)
		s.Equal(2*time.Second, cfg.Server.ReadTimeout)
		s.Equal("file", cfg.Server.InternalAddr)
	})

	s.Run("flags override environment and file", func() {
		vars := map[string]string{internal.EnvAPIAddr: "env", internal.EnvInternalAddr: "env"}
		args := append([]string{"--api-addr", "flag"}, cfgArgs...)

		cfg, err := s.load(inputs{args: args, files: files, vars: vars})

		s.Require().NoError(err)
		s.Equal("flag", cfg.Server.APIAddr)
		s.Equal("env", cfg.Server.InternalAddr)
	})

	s.Run("a flag set to its default value still overrides", func() {
		vars := map[string]string{internal.EnvAPIAddr: "env"}

		cfg, err := s.load(inputs{args: []string{"--api-addr", internal.DefaultAPIAddr}, vars: vars})

		s.Require().NoError(err)
		s.Equal(internal.DefaultAPIAddr, cfg.Server.APIAddr)
	})

	s.Run("empty environment variable counts as unset", func() {
		cfg, err := s.load(inputs{vars: map[string]string{internal.EnvAPIAddr: ""}})

		s.Require().NoError(err)
		s.Equal(internal.DefaultAPIAddr, cfg.Server.APIAddr)
	})
}

func (s *ServerSuite) TestConfigFileLocation() {
	files := map[string]string{
		"/flag.yaml": "api-addr: from-flag-file\n",
		"/env.yaml":  "api-addr: from-env-file\n",
	}

	s.Run("path from environment", func() {
		cfg, err := s.load(inputs{vars: map[string]string{internal.EnvConfig: "/env.yaml"}, files: files})

		s.Require().NoError(err)
		s.Equal("from-env-file", cfg.Server.APIAddr)
	})

	s.Run("flag path wins over environment path", func() {
		cfg, err := s.load(inputs{
			args: []string{"--config=/flag.yaml"}, vars: map[string]string{internal.EnvConfig: "/env.yaml"}, files: files,
		})

		s.Require().NoError(err)
		s.Equal("from-flag-file", cfg.Server.APIAddr)
	})

	s.Run("no path reads no file", func() {
		sources := config.Sources{
			LookupEnv: func(string) (string, bool) { return "", false },
			ReadFile: func(path string) ([]byte, error) {
				s.Failf("unexpected read", "path %s", path)

				return nil, errors.New("unexpected read")
			},
		}

		_, err := config.LoadServer(nil, sources)

		s.Require().NoError(err)
	})

	s.Run("missing file named by flag", func() {
		_, err := s.load(inputs{args: []string{flagConfig, "/missing.yaml"}, files: files})

		s.Require().ErrorIs(err, apperror.ErrConfigFile)
		s.Require().ErrorIs(err, fs.ErrNotExist)
	})

	s.Run("missing file named by environment", func() {
		_, err := s.load(inputs{vars: map[string]string{internal.EnvConfig: "/missing.yaml"}})

		s.Require().ErrorIs(err, apperror.ErrConfigFile)
	})

	s.Run("empty file is valid", func() {
		_, err := s.load(inputs{args: []string{flagConfig, appPath}, files: map[string]string{appPath: ""}})

		s.Require().NoError(err)
	})
}

func (s *ServerSuite) TestInvalidInput() {
	fromFile := func(content string) error {
		s.T().Helper()
		_, err := s.load(inputs{args: []string{flagConfig, appPath}, files: map[string]string{appPath: content}})

		return err
	}

	s.Run("unknown file key names the file", func() {
		err := fromFile("nope: 1\n")

		s.Require().ErrorIs(err, apperror.ErrUnknownKey)
		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Contains(err.Error(), appPath)
	})

	s.Run("config key inside the file", func() {
		s.Require().ErrorIs(fromFile("config: /other.yaml\n"), apperror.ErrUnknownKey)
	})

	s.Run("malformed file", func() {
		s.Require().ErrorIs(fromFile("api-addr: [unclosed\n"), apperror.ErrConfigFile)
	})

	s.Run("file value of the wrong type", func() {
		s.Require().ErrorIs(fromFile("read-timeout: soon\n"), apperror.ErrInvalidValue)
	})

	s.Run("invalid environment value names the variable", func() {
		_, err := s.load(inputs{vars: map[string]string{internal.EnvReadTimeout: "soon"}})

		s.Require().ErrorIs(err, apperror.ErrInvalidValue)
		s.Contains(err.Error(), internal.EnvReadTimeout)
	})

	s.Run("every invalid environment value is reported", func() {
		vars := map[string]string{internal.EnvReadTimeout: "soon", internal.EnvShutdownDelay: "later"}

		_, err := s.load(inputs{vars: vars})

		s.Require().Error(err)
		s.Contains(err.Error(), internal.EnvReadTimeout)
		s.Contains(err.Error(), internal.EnvShutdownDelay)
	})

	s.Run("unknown flag", func() {
		_, err := s.load(inputs{args: []string{"--nope"}})

		s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
		s.Require().ErrorIs(err, apperror.ErrUsage)
	})

	s.Run("flag value of the wrong type", func() {
		_, err := s.load(inputs{args: []string{"--read-timeout", "soon"}})

		s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
	})

	s.Run("positional arguments", func() {
		_, err := s.load(inputs{args: []string{"extra"}})

		s.Require().ErrorIs(err, apperror.ErrUsage)
	})

	s.Run("help wraps flag.ErrHelp", func() {
		_, err := s.load(inputs{args: []string{"-h"}})

		s.Require().ErrorIs(err, flag.ErrHelp)
		s.Require().NotErrorIs(err, apperror.ErrUsage)
	})

	s.Run("the CLI section of the file is accepted and ignored", func() {
		s.Require().NoError(fromFile("version:\n  short: true\n"))
	})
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
		Command: "version",
		Args:    []string{},
		Version: config.Version{Short: false},
	}, cfg)
}

func (s *CLISuite) TestGlobalSettings() {
	s.Run("log level and format through every source", func() {
		files := map[string]string{appPath: "log-level: warn\nlog-format: json\n"}
		cfgArgs := []string{flagConfig, appPath}

		fromFile, err := s.load(inputs{args: append(cfgArgs, "version"), files: files})
		s.Require().NoError(err)
		s.Equal(config.Logging{Level: "warn", Format: "json"}, fromFile.Logging)

		fromEnv, err := s.load(inputs{
			args: append(cfgArgs, "version"), files: files,
			vars: map[string]string{internal.EnvLogLevel: "debug", internal.EnvLogFormat: "text"},
		})
		s.Require().NoError(err)
		s.Equal(config.Logging{Level: "debug", Format: "text"}, fromEnv.Logging)

		fromFlag, err := s.load(inputs{
			args: append(cfgArgs, "--log-level", "error", "version"), files: files,
			vars: map[string]string{internal.EnvLogLevel: "debug"},
		})
		s.Require().NoError(err)
		s.Equal("error", fromFlag.Logging.Level)
	})

	s.Run("config file path from environment", func() {
		cfg, err := s.load(inputs{
			args: []string{"version"}, vars: map[string]string{internal.EnvConfig: appPath},
			files: map[string]string{appPath: "log-level: warn\n"},
		})

		s.Require().NoError(err)
		s.Equal("warn", cfg.Logging.Level)
	})

	s.Run("missing config file", func() {
		_, err := s.load(inputs{args: []string{flagConfig, "/missing.yaml", "version"}})

		s.Require().ErrorIs(err, apperror.ErrConfigFile)
	})

	s.Run("invalid environment value", func() {
		_, err := s.load(inputs{args: []string{"version"}, vars: map[string]string{internal.EnvVersionShort: "maybe"}})

		s.Require().ErrorIs(err, apperror.ErrInvalidValue)
		s.Contains(err.Error(), internal.EnvVersionShort)
	})

	s.Run("unknown global flag", func() {
		_, err := s.load(inputs{args: []string{"--nope", "version"}})

		s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
	})

	s.Run("global flag after the command name belongs to the command", func() {
		_, err := s.load(inputs{args: []string{"version", "--log-level", "debug"}})

		s.Require().ErrorIs(err, apperror.ErrInvalidFlag)
	})

	s.Run("server keys in the file are accepted and ignored", func() {
		_, err := s.load(inputs{
			args: []string{flagConfig, appPath, "version"}, files: map[string]string{appPath: "api-addr: :1\n"},
		})

		s.Require().NoError(err)
	})

	s.Run("unknown file key", func() {
		_, err := s.load(inputs{
			args: []string{flagConfig, appPath, "version"}, files: map[string]string{appPath: "nope: 1\n"},
		})

		s.Require().ErrorIs(err, apperror.ErrUnknownKey)
	})
}

// TestEverySettingThroughEverySource checks the wiring of each CLI setting like the server test does: flag,
// environment variable and YAML key each change exactly the field the setting belongs to.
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
	}
	command := map[string]cliCase{
		"short": {"version:\n  short", "true", func(c config.CLIConfig) any { return c.Version.Short }, true},
	}
	commandName := []string{"version"}

	// check runs every setting of register through all sources. Global flags precede the command name, command
	// flags follow it.
	check := func(register func(*internal.Set), cases map[string]cliCase, flagsFirst bool) {
		set := internal.NewSet("test")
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
	fileArgs := []string{flagConfig, appPath, "version"}
	files := map[string]string{appPath: "version:\n  short: true\n"}

	s.Run("by flag", func() {
		cfg, err := s.load(inputs{args: []string{"version", "--short"}})

		s.Require().NoError(err)
		s.True(cfg.Version.Short)
	})

	s.Run("by environment", func() {
		cfg, err := s.load(inputs{args: []string{"version"}, vars: map[string]string{internal.EnvVersionShort: "true"}})

		s.Require().NoError(err)
		s.True(cfg.Version.Short)
	})

	s.Run("by file section", func() {
		cfg, err := s.load(inputs{args: fileArgs, files: files})

		s.Require().NoError(err)
		s.True(cfg.Version.Short)
	})

	s.Run("flag overrides environment and file", func() {
		cfg, err := s.load(inputs{
			args: []string{flagConfig, appPath, "version", "--short=false"}, files: files,
			vars: map[string]string{internal.EnvVersionShort: "true"},
		})

		s.Require().NoError(err)
		s.False(cfg.Version.Short)
	})

	s.Run("unknown key in the section", func() {
		_, err := s.load(inputs{args: fileArgs, files: map[string]string{appPath: "version:\n  nope: 1\n"}})

		s.Require().ErrorIs(err, apperror.ErrUnknownKey)
	})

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
			cfg, err := s.load(inputs{args: []string{"--log-level", "debug", "lines", helpFlag, "x"}})

			s.Require().NoError(err, helpFlag)
			s.Equal("help", cfg.Command)
			s.Equal([]string{"lines"}, cfg.Args)
			s.Equal("debug", cfg.Logging.Level)
		}
	})

	s.Run("-h later in the arguments of a command is an ordinary argument", func() {
		cfg, err := s.load(inputs{args: []string{"lines", "a.txt", "-h"}})

		s.Require().NoError(err)
		s.Equal("lines", cfg.Command)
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

func (s *UsageSuite) TestServerUsage() {
	var out bytes.Buffer

	config.WriteServerUsage(&out)

	text := out.String()
	s.Contains(text, "Usage: server [flags]")
	s.Contains(text,
		"--api-addr string\n        listen address of the API server (default :8080) [env FIREFLY_API_ADDR]\n")
	s.Contains(text, "--shutdown-timeout duration\n")
	s.Contains(text, "(default 30s) [env FIREFLY_SHUTDOWN_TIMEOUT]")
	s.Contains(text, "--config string\n        path to the YAML config file [env FIREFLY_CONFIG]\n")
	s.Contains(text, "--log-format string\n        log format: json or text (default json)")
	s.NotContains(text, "--short")
}

func (s *UsageSuite) TestCLIUsage() {
	s.Run("global flags", func() {
		var out bytes.Buffer

		config.WriteCLIUsage(&out, "")

		s.Contains(out.String(), "Global flags:")
		s.Contains(out.String(), "--log-format string\n        log format: json or text (default text)")
		s.NotContains(out.String(), "--api-addr")
	})

	s.Run("command flags", func() {
		var out bytes.Buffer

		config.WriteCLIUsage(&out, "version")

		s.Contains(out.String(), "Flags:")
		s.Contains(out.String(),
			"--short\n        print only the version number (default false) [env FIREFLY_VERSION_SHORT]\n")
	})

	s.Run("command without flags prints nothing", func() {
		var out bytes.Buffer

		config.WriteCLIUsage(&out, "help")

		s.Empty(out.String())
	})
}

func TestConfig(t *testing.T) {
	suite.Run(t, new(ServerSuite))
	suite.Run(t, new(CLISuite))
	suite.Run(t, new(UsageSuite))
}
