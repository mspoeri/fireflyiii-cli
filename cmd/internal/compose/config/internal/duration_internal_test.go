//go:build unit

package internal

import (
	"flag"
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
	"go.yaml.in/yaml/v3"

	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

type DurationSuite struct {
	suite.Suite
}

func (s *DurationSuite) TestMissesUnit() {
	for raw, want := range map[string]bool{
		"5": true, "5.5": true, "1m30.5": true, "1.5": true, "-5": true, "+5": true, ".5": true, "1m30": true,
		"0": false, "-0": false, "5s": false, "1m30s": false, "": false, "abc": false, "5x": false,
		"1u": false, "5n": false, "5µ": false, "1m30u": false, "-": false, ".": false,
		"0x10": false, "99999999999999999999": false,
	} {
		s.Equal(want, MissesUnit(raw), raw)
	}
}

func (s *DurationSuite) TestFlag() {
	set := NewSet("t")
	Define(set, Setting[time.Duration]{Flag: "wait", Default: time.Minute})
	getter, ok := set.FS.Lookup("wait").Value.(flag.Getter)
	s.Require().True(ok)
	s.Equal(time.Minute, getter.Get())
	s.Equal("1m0s", set.FS.Lookup("wait").DefValue)

	s.Require().NoError(set.FS.Parse([]string{"--wait", "1m30s"}))
	s.Equal(90*time.Second, getter.Get())

	s.Require().ErrorIs(getter.Set("5"), ErrMissingUnit)
	s.Require().ErrorIs(getter.Set("abc"), errParse)
	s.Equal(90*time.Second, getter.Get(), "an invalid value changes nothing")
}

func (s *DurationSuite) TestCheckDurations() {
	type section struct {
		Wait *time.Duration `yaml:"wait"`
	}
	type file struct {
		Name    *string        `yaml:"name"`
		Timeout *time.Duration `yaml:"timeout"`
		Section section        `yaml:"section"`
	}
	check := func(content string) (file, error) {
		var node yaml.Node
		s.Require().NoError(yaml.Unmarshal([]byte(content), &node))
		if err := checkDurations(&node, reflect.TypeFor[file](), ""); err != nil {
			return file{}, err
		}
		var f file
		s.Require().NoError(node.Decode(&f), content)

		return f, nil
	}

	s.Run("names the path of the key and the value as written", func() {
		for content, want := range map[string]string{
			"timeout: 5":                      `timeout: "5"`,
			"timeout: 1.50":                   `timeout: "1.50"`,
			"timeout: \"5\"":                  `timeout: "5"`,
			"name: 5\nsection: {wait: 7}":     `section.wait: "7"`,
			"timeout: 5\nsection:\n  wait: 7": `timeout: "5"`,
		} {
			_, err := check(content)

			s.Require().ErrorIs(err, apperror.ErrInvalidValue, content)
			s.Require().EqualError(err, "invalid value: "+want+": missing unit; give a unit, for example 30s or 2m")
		}
	})

	s.Run("takes a bare 0 and values with a unit", func() {
		f, err := check("name: 0\ntimeout: 0\nsection:\n  wait: 2m\n")

		s.Require().NoError(err)
		s.Equal("0", *f.Name)
		s.Zero(*f.Timeout)
		s.Equal(2*time.Minute, *f.Section.Wait)
	})

	s.Run("leaves values without content alone", func() {
		for _, content := range []string{"", "# comment", "timeout:", "section:", "other: 1"} {
			f, err := check(content)

			s.Require().NoError(err, content)
			s.Equal(file{}, f)
		}
	})
}

func TestDuration(t *testing.T) {
	suite.Run(t, new(DurationSuite))
}
