//go:build unit

package internal_test

import (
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
	set := internal.NewSet()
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

// binaries lists the top-level settings of the binary.
func binaries() map[string]func(*internal.Set) {
	return map[string]func(*internal.Set){
		"ff3": internal.RegisterCLI,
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

		// An environment variable belongs to exactly one setting.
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
	set := internal.NewSet()
	internal.Define(set, internal.Timeout())
	internal.Define(set, internal.VersionShort())
	timeout, short := set.Docs()[0], set.Docs()[1]

	s.Equal("duration", timeout.Type)
	s.Equal("30s", timeout.Default)
	s.Empty(short.Type, "a bool flag has no type word")

	value := time.Minute
	internal.Given(set, &value, internal.Timeout())
	s.Equal(time.Minute, value, "not given")
	s.Require().NoError(timeout.Set("3s"))
	s.Require().ErrorIs(timeout.Set("5"), internal.ErrMissingUnit)
	internal.Given(set, &value, internal.Timeout())
	s.Equal(3*time.Second, value, "an invalid value changes nothing")
}

func (s *SettingsSuite) TestWriteUsage() {
	s.Run("writes a titled section with env names and defaults", func() {
		set := internal.NewSet()
		internal.RegisterVersion(set)
		var out strings.Builder

		set.WriteUsage(&out, "Flags")

		s.Equal("\nFlags:\n  --short\n        print only the version number (default false) [env FIREFLY_VERSION_SHORT]\n",
			out.String())
	})

	s.Run("writes nothing without flags", func() {
		var out strings.Builder

		internal.NewSet().WriteUsage(&out, "Flags")

		s.Empty(out.String())
	})
}

func (s *SettingsSuite) TestParseFile() {
	s.Run("decodes all key types", func() {
		f, err := internal.ParseFile([]byte(
			"log-level: debug\nversion:\n  short: true\n"))

		s.Require().NoError(err)
		s.Equal("debug", *f.LogLevel)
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

	s.Run("a setting without a value is an error that names the key", func() {
		top, sections := yamlKeys()
		contents := map[string]string{}
		for _, key := range top {
			contents[key] = key + ":"
		}
		for section, settings := range sections {
			for _, key := range settings {
				contents[section+"."+key] = section + ":\n  " + key + ":"
			}
		}
		for key, content := range contents {
			for _, value := range []string{"", " ~", " null", " # comment"} {
				_, err := internal.ParseFile([]byte(content + value + "\n"))

				s.Require().ErrorIs(err, apperror.ErrInvalidValue, content+value)
				s.Require().EqualError(err, "invalid value: no value for "+key+"; give a value or remove the line")
			}
		}
	})

	s.Run("all settings without a value are reported, also through an alias", func() {
		_, err := internal.ParseFile([]byte("url: &x\nversion:\n  short:\ntoken: *x\nlog-level: info\n"))

		s.Require().EqualError(err, "invalid value: no value for token, url, version.short; give a value or remove the line")
	})

	s.Run("a second document is an error, whatever it holds", func() {
		for _, content := range []string{
			"url: a\n---\ntoken: b\n", "---\nurl: a\n---\n", "---\n---\nurl: a\n", "url: a\n---\n[unclosed\n",
		} {
			_, err := internal.ParseFile([]byte(content))

			s.Require().ErrorIs(err, apperror.ErrConfigFile, content)
		}
		_, err := internal.ParseFile([]byte("url: a\n---\ntoken: b\n"))
		s.Require().EqualError(err,
			"invalid config file: more than one YAML document; only one --- is allowed, at the top")
	})

	s.Run("one document may be marked at its start and its end", func() {
		for _, content := range []string{"---\nurl: a\n", "# comment\n---\nurl: a\n...\n"} {
			f, err := internal.ParseFile([]byte(content))

			s.Require().NoError(err, content)
			s.Equal("a", *f.URL)
		}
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
		_, err := internal.ParseFile([]byte("log-level: [unclosed\n"))

		s.Require().ErrorIs(err, apperror.ErrConfigFile)
		s.Require().NotErrorIs(err, apperror.ErrUnknownKey)
	})

	s.Run("wrong value types are reported on one line", func() {
		_, err := internal.ParseFile([]byte("log-level: [a]\nversion:\n  short: maybe\n"))

		s.Require().ErrorIs(err, apperror.ErrInvalidValue)
		s.NotContains(err.Error(), "\n")
		s.Contains(err.Error(), "; ")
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
