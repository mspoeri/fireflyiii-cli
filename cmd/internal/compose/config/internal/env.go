package internal

// Environment variable names. They are written out in full; the prefix is part of each name.
const (
	EnvConfig    = "APP_CONFIG"
	EnvLogLevel  = "APP_LOG_LEVEL"
	EnvLogFormat = "APP_LOG_FORMAT"

	EnvAPIAddr              = "APP_API_ADDR"
	EnvInternalAddr         = "APP_INTERNAL_ADDR"
	EnvReadHeaderTimeout    = "APP_READ_HEADER_TIMEOUT"
	EnvReadTimeout          = "APP_READ_TIMEOUT"
	EnvWriteTimeout         = "APP_WRITE_TIMEOUT"
	EnvInternalWriteTimeout = "APP_INTERNAL_WRITE_TIMEOUT"
	EnvIdleTimeout          = "APP_IDLE_TIMEOUT"
	EnvShutdownDelay        = "APP_SHUTDOWN_DELAY"
	EnvShutdownTimeout      = "APP_SHUTDOWN_TIMEOUT"

	EnvVersionShort = "APP_VERSION_SHORT"
)
