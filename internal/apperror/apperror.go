package apperror

import "errors"

// sentinel is an error that matches its parent under [errors.Is] while keeping a single-line message.
type sentinel struct {
	msg    string
	parent error
}

func (s *sentinel) Error() string { return s.msg }

func (s *sentinel) Unwrap() error { return s.parent }

func newSentinel(msg string, parent error) error {
	return &sentinel{msg: msg, parent: parent}
}

// Error hierarchy: [errors.Is](err, ErrUsage) matches every error below it.
//
//	ErrUsage
//	├── ErrInvalidFlag
//	└── ErrConfig
//	    ├── ErrConfigFile
//	    │   └── ErrUnknownKey
//	    └── ErrInvalidValue
var (
	// ErrUsage marks errors caused by how the program was invoked; the mains map it to exit code 2.
	ErrUsage = errors.New("usage error")
	// ErrInvalidFlag marks command-line flag parse errors.
	ErrInvalidFlag = newSentinel("invalid flag", ErrUsage)
	// ErrConfig marks errors in the environment or config file input.
	ErrConfig = newSentinel("invalid configuration", ErrUsage)
	// ErrConfigFile marks a config file that cannot be read or parsed.
	ErrConfigFile = newSentinel("invalid config file", ErrConfig)
	// ErrUnknownKey marks a config file key that is not a flag name.
	ErrUnknownKey = newSentinel("unknown key", ErrConfigFile)
	// ErrInvalidValue marks a setting value (flag, environment or file) that is rejected.
	ErrInvalidValue = newSentinel("invalid value", ErrConfig)
)
