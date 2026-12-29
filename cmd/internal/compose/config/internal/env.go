package internal

// Environment variable names. They are written out in full; the prefix is part of each name.
const (
	EnvConfig    = "FIREFLY_CONFIG"
	EnvLogLevel  = "FIREFLY_LOG_LEVEL"
	EnvLogFormat = "FIREFLY_LOG_FORMAT"
	EnvURL       = "FIREFLY_URL"
	EnvToken     = "FIREFLY_TOKEN"
	EnvTimeout   = "FIREFLY_TIMEOUT"
	EnvReadOnly  = "FIREFLY_READ_ONLY"

	EnvVersionShort = "FIREFLY_VERSION_SHORT"
)

// Environment variables of the system. They are no settings, but give the default place of the config file.
const (
	EnvConfigHome = "XDG_CONFIG_HOME"
	EnvHome       = "HOME"
)
