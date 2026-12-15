package paramlimit

import (
	"log/slog"

	"paramlimit/logger"
)

// Not reported: a type the logger package declares is the logger, so 3 count.
func wrappedLogger(name, email string, age int, log *logger.Log) error {
	return nil
}

// Reported: only the first wrapped logger is exempt, so the second makes 4.
func twoWrappedLoggers(log *logger.Log, audit *logger.Log, name, email string, age int) error { // want `twoWrappedLoggers has 4 domain parameters`
	return nil
}

// Reported: one logger limit spans both matches, so the wrapped logger after
// a slog.Logger counts.
func mixedLoggers(log *slog.Logger, audit *logger.Log, name, email string, age int) error { // want `mixedLoggers has 4 domain parameters`
	return nil
}

// Reported: error has no package, so it is not a logger and counts.
func errorParam(cause error, name, email string, age int) error { // want `errorParam has 4 domain parameters`
	return nil
}
