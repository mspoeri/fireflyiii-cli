package port

import "errors"

// Errors of [ConfigWriter]. Their texts are part of the output of the CLI.
var (
	// ErrFileUnusable marks a file that cannot be read, or a directory in which no file can be written.
	ErrFileUnusable = errors.New("cannot use the config file")
	// ErrFileNotEditable marks a file whose content does not allow another address or token.
	ErrFileNotEditable = errors.New("cannot change the config file")
	// ErrFileNotReplaced marks a failure of the last step of saving.
	ErrFileNotReplaced = errors.New("cannot write the config file")
)

// LeftFileError comes with another error of [ConfigWriter.Save]: the temporary file at Path is still there.
type LeftFileError struct {
	Path  string
	Cause error
}

// Error names the file and the cause.
func (e *LeftFileError) Error() string {
	return "cannot remove the temporary file " + e.Path + ": " + e.Cause.Error()
}

// Unwrap returns the cause.
func (e *LeftFileError) Unwrap() error { return e.Cause }
