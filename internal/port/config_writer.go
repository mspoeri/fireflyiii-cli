package port

// ConfigWriter changes the config file. The settings are not read through it, but in cmd/internal/compose/config.
type ConfigWriter interface {
	// Find describes the file, which need not exist yet. It reports [ErrFileUnusable] and [ErrFileNotEditable] as Save
	// does, but changes nothing, so it cannot notice a directory in which no file can be written.
	Find() (ConfigFileInfo, error)
	// Save writes the address and the token into the file and keeps its other settings. beforeReplace runs when
	// everything is prepared and only the last step is left: if it fails, Save returns its error and changes nothing.
	//
	// The other errors are [ErrFileUnusable], [ErrFileNotEditable], and [ErrFileNotReplaced], the only one after a
	// successful beforeReplace. After each of them the file is as before. A [LeftFileError] can come with any error.
	Save(address, token string, beforeReplace func() error) error
}

// ConfigFileInfo describes the config file.
type ConfigFileInfo struct {
	// Path is the place of the file. If the named file is a link, it is the file behind the link.
	Path   string
	Exists bool
	// ReadableByOthers tells that other users of the computer can read the file. Save ends this.
	ReadableByOthers bool
}
