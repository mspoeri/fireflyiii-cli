package internal

// Environment variable names. They are written out in full; the prefix is part of each name.
const (
	EnvConfig    = "FIREFLY_CONFIG"
	EnvLogLevel  = "FIREFLY_LOG_LEVEL"
	EnvLogFormat = "FIREFLY_LOG_FORMAT"

	EnvAPIAddr              = "FIREFLY_API_ADDR"
	EnvInternalAddr         = "FIREFLY_INTERNAL_ADDR"
	EnvReadHeaderTimeout    = "FIREFLY_READ_HEADER_TIMEOUT"
	EnvReadTimeout          = "FIREFLY_READ_TIMEOUT"
	EnvWriteTimeout         = "FIREFLY_WRITE_TIMEOUT"
	EnvInternalWriteTimeout = "FIREFLY_INTERNAL_WRITE_TIMEOUT"
	EnvIdleTimeout          = "FIREFLY_IDLE_TIMEOUT"
	EnvShutdownDelay        = "FIREFLY_SHUTDOWN_DELAY"
	EnvShutdownTimeout      = "FIREFLY_SHUTDOWN_TIMEOUT"

	EnvVersionShort = "FIREFLY_VERSION_SHORT"
)
