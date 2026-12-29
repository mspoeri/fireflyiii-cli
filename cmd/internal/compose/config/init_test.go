//go:build unit

package config_test

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
)

type InitSuite struct {
	suite.Suite
}

// load loads the configuration on a system without any file.
func (s *InitSuite) load(vars map[string]string, args ...string) (config.CLIConfig, error) {
	s.T().Helper()
	sources := inputs{vars: vars}.sources(s.T())
	sources.Lstat = func(path string) (fs.FileInfo, error) {
		return nil, &fs.PathError{Op: "lstat", Path: path, Err: fs.ErrNotExist}
	}

	return config.LoadCLI(args, sources)
}

func (s *InitSuite) TestInit() {
	for name, tc := range map[string]struct {
		vars map[string]string
		args []string
		want config.Init
	}{
		"the default place": {
			vars: map[string]string{"HOME": "/h"}, args: []string{"init"}, want: config.Init{Path: "/h/.config/ff3.yaml"},
		},
		"no place": {args: []string{"init"}},
		"a file that does not exist, named by a variable": {
			vars: map[string]string{"HOME": "/h", "FIREFLY_CONFIG": "/v.yaml"}, args: []string{"init"},
			want: config.Init{Path: "/v.yaml"},
		},
		"a file that does not exist, named by the flag": {
			vars: map[string]string{"FIREFLY_CONFIG": "/v.yaml"}, args: []string{"--config", "/f.yaml", "init", "--dry-run"},
			want: config.Init{Path: "/f.yaml", NamedByFlag: true, DryRun: true},
		},
		"variables that win over the file": {
			vars: map[string]string{"HOME": "/h", "FIREFLY_URL": "u", "FIREFLY_TOKEN": "t"}, args: []string{"init"},
			want: config.Init{Path: "/h/.config/ff3.yaml", Overrides: []string{"FIREFLY_URL", "FIREFLY_TOKEN"}},
		},
		"an empty variable does not": {
			vars: map[string]string{"HOME": "/h", "FIREFLY_TOKEN": ""}, args: []string{"init"},
			want: config.Init{Path: "/h/.config/ff3.yaml"},
		},
	} {
		s.Run(name, func() {
			cfg, err := s.load(tc.vars, tc.args...)

			s.Require().NoError(err)
			s.Equal("init", cfg.Command)
			s.Equal(tc.want, cfg.Init)
		})
	}
}

func (s *InitSuite) TestHelp() {
	for _, args := range [][]string{{"init", "--help"}, {"init", "--dry-run", "-h"}} {
		cfg, err := s.load(nil, args...)

		s.Require().NoError(err)
		s.Equal("help", cfg.Command)
		s.Equal([]string{"init"}, cfg.Args)
	}
}

func (s *InitSuite) TestErrors() {
	for want, args := range map[string][]string{
		"usage error: init takes no arguments, see 'ff3 help init'": {"init", "SECRET"},
		"invalid flag: flag provided but not defined: -nope":        {"init", "--nope=SECRET"},
		"invalid flag: --dry-run: expected true or false":           {"init", "--dry-run=SECRET"},
		`usage error: init: unexpected argument "--token="; global flags go before the command, see 'ff3 help'`: {
			"init", "--token=SECRET",
		},
	} {
		_, err := s.load(nil, args...)

		s.Require().ErrorIs(err, apperror.ErrUsage)
		s.Require().EqualError(err, want)
	}
}

func TestInit(t *testing.T) {
	suite.Run(t, new(InitSuite))
}
