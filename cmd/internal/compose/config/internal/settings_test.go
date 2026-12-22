//go:build unit

package internal_test

import (
	"flag"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config/internal"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

type SettingsSuite struct {
	suite.Suite
}

// yamlKeys returns the top-level keys of the File model and the keys of each nested section.
func yamlKeys() ([]string, map[string][]string) {
	var top []string
	sections := map[string][]string{}
	t := reflect.TypeFor[internal.File]()
	for field := range t.Fields() {
		key := field.Tag.Get("yaml")
		if field.Type.Kind() != reflect.Struct {
			top = append(top, key)

			continue
		}
		for nested := range field.Type.Fields() {
			sections[key] = append(sections[key], nested.Tag.Get("yaml"))
		}
	}

	return top, sections
}

// docs returns the documentation of the flags of one binary or command.
func docs(register func(*internal.Set)) []internal.Doc {
	set := internal.NewSet("test")
	register(set)

	return set.Docs()
}

// commands lists the CLI commands that have settings of their own and the function that registers their flags. A
// command with settings is added here; the tests below cover every entry.
func commands() map[string]func(*internal.Set) {
	return map[string]func(*internal.Set){
		"version": internal.RegisterVersion,
	}
}

// binaries lists the top-level settings of the two binaries.
func binaries() map[string]func(*internal.Set) {
	return map[string]func(*internal.Set){
		"server":  internal.RegisterServer,
		"firefly": internal.RegisterCLI,
	}
}

func (s *SettingsSuite) TestEverySettingIsComplete() {
	for _, group := range []map[string]func(*internal.Set){binaries(), commands()} {
		for name, register := range group {
			for _, d := range docs(register) {
				s.Run(name+"/"+d.Flag, func() {
					s.NotEmpty(d.Flag)
					s.NotEmpty(d.Usage)
					s.NotEmpty(d.Env)
				})
			}
		}
	}
}

func (s *SettingsSuite) TestEnvNamesAreUniqueAndFollowTheConvention() {
	envOwner := map[string]string{} // env name -> owner
	check := func(owner string, d internal.Doc, prefix string) {
		want := "FIREFLY_" + prefix + strings.ToUpper(strings.ReplaceAll(d.Flag, "-", "_"))
		s.Equal(want, d.Env, "setting %s", owner+d.Flag)

		// The same top-level flag appears once per binary (log-format has different defaults) and keeps one name.
		if previous, ok := envOwner[d.Env]; ok {
			s.Equal(previous, owner+d.Flag, "env %s is used by two settings", d.Env)
		}
		envOwner[d.Env] = owner + d.Flag
	}
	for _, register := range binaries() {
		seen := map[string]bool{}
		for _, d := range docs(register) {
			s.False(seen[d.Flag], "flag %s defined twice", d.Flag)
			seen[d.Flag] = true
			check("", d, "")
		}
	}
	for name, register := range commands() {
		for _, d := range docs(register) {
			check(name+".", d, strings.ToUpper(name)+"_")
		}
	}
}

func (s *SettingsSuite) TestYAMLKeysMatchFlags() {
	top, sections := yamlKeys()

	wantTop := map[string]bool{}
	for _, register := range binaries() {
		for _, d := range docs(register) {
			if d.Flag != internal.Config().Flag { // the file cannot name itself
				wantTop[d.Flag] = true
			}
		}
	}
	wantSections := map[string][]string{}
	for name, register := range commands() {
		for _, d := range docs(register) {
			wantSections[name] = append(wantSections[name], d.Flag)
		}
	}

	s.ElementsMatch(keys(wantTop), top)
	s.Equal(wantSections, sections)
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}

	return out
}

func (s *SettingsSuite) TestDefine() {
	s.Run("registers every documented flag with its default and usage", func() {
		set := internal.NewSet("t")
		internal.RegisterServer(set)

		for _, d := range set.Docs() {
			f := set.FS.Lookup(d.Flag)
			s.Require().NotNil(f, d.Flag)
			s.Equal(d.Usage, f.Usage)
			s.Equal(d.Default, f.DefValue)
		}
		s.Nil(set.FS.Lookup(internal.VersionShort().Flag))
		s.Equal(internal.DefaultAPIAddr, set.FS.Lookup(internal.APIAddr().Flag).DefValue)
		s.Equal(internal.DefaultShutdownTimeout.String(), set.FS.Lookup(internal.ShutdownTimeout().Flag).DefValue)
	})

	s.Run("log format default differs per binary", func() {
		server := internal.NewSet("s")
		internal.RegisterServer(server)
		cli := internal.NewSet("c")
		internal.RegisterCLI(cli)

		s.Equal("json", server.FS.Lookup("log-format").DefValue)
		s.Equal("text", cli.FS.Lookup("log-format").DefValue)
	})

	s.Run("flags are typed from the setting", func() {
		set := internal.NewSet("t")
		internal.RegisterServer(set)
		internal.RegisterVersion(set)

		s.Require().NoError(set.FS.Parse([]string{"--read-timeout=3s", "--short", "--api-addr=:1"}))

		value := func(name string) any {
			getter, ok := set.FS.Lookup(name).Value.(flag.Getter)
			s.Require().True(ok, name)

			return getter.Get()
		}
		s.Equal(3*time.Second, value("read-timeout"))
		s.Equal(true, value("short"))
		s.Equal(":1", value("api-addr"))
	})
}

func (s *SettingsSuite) TestWriteUsage() {
	s.Run("writes a titled section with env names and defaults", func() {
		set := internal.NewSet("t")
		internal.RegisterVersion(set)
		var out strings.Builder

		set.WriteUsage(&out, "Flags")

		s.Equal("\nFlags:\n  --short\n        print only the version number (default false) [env FIREFLY_VERSION_SHORT]\n",
			out.String())
	})

	s.Run("writes nothing without flags", func() {
		var out strings.Builder

		internal.NewSet("t").WriteUsage(&out, "Flags")

		s.Empty(out.String())
	})
}

func (s *SettingsSuite) TestParseFile() {
	s.Run("decodes all key types", func() {
		f, err := internal.ParseFile([]byte(
			"log-level: debug\napi-addr: ':1'\nshutdown-delay: 7s\nversion:\n  short: true\n"))

		s.Require().NoError(err)
		s.Equal("debug", *f.LogLevel)
		s.Equal(":1", *f.APIAddr)
		s.Equal(7*time.Second, *f.ShutdownDelay)
		s.True(*f.Version.Short)
		s.Nil(f.LogFormat)
	})

	s.Run("empty file is valid", func() {
		f, err := internal.ParseFile(nil)

		s.Require().NoError(err)
		s.Equal(internal.File{}, f)
	})

	s.Run("null section is valid", func() {
		_, err := internal.ParseFile([]byte("version:\n"))

		s.Require().NoError(err)
	})

	s.Run("unknown key", func() {
		_, err := internal.ParseFile([]byte("nope: 1\n"))

		s.Require().ErrorIs(err, apperror.ErrUnknownKey)
	})

	s.Run("unknown key in a section is reported with its path", func() {
		_, err := internal.ParseFile([]byte("version:\n  nope: 1\nzzz: 1\naaa: 1\n"))

		s.Require().ErrorIs(err, apperror.ErrUnknownKey)
		s.Contains(err.Error(), "aaa, version.nope, zzz")
	})

	s.Run("config key is unknown", func() {
		_, err := internal.ParseFile([]byte("config: /x.yaml\n"))

		s.Require().ErrorIs(err, apperror.ErrUnknownKey)
	})

	s.Run("syntax error", func() {
		_, err := internal.ParseFile([]byte("api-addr: [unclosed\n"))

		s.Require().ErrorIs(err, apperror.ErrConfigFile)
		s.Require().NotErrorIs(err, apperror.ErrUnknownKey)
	})

	s.Run("wrong value types are reported on one line", func() {
		_, err := internal.ParseFile([]byte("shutdown-timeout: soon\nversion:\n  short: maybe\n"))

		s.Require().ErrorIs(err, apperror.ErrInvalidValue)
		s.NotContains(err.Error(), "\n")
		s.Contains(err.Error(), "; ")
	})

	s.Run("wrong value type", func() {
		for _, content := range []string{"shutdown-timeout: soon\n", "version:\n  short: maybe\n", "api-addr: [a]\n"} {
			_, err := internal.ParseFile([]byte(content))

			s.Require().ErrorIs(err, apperror.ErrInvalidValue, content)
		}
	})

	s.Run("top level is not a mapping", func() {
		_, err := internal.ParseFile([]byte("- a\n- b\n"))

		s.Require().Error(err)
		s.Require().ErrorIs(err, apperror.ErrUsage)
	})
}

func TestSettings(t *testing.T) {
	suite.Run(t, new(SettingsSuite))
}
