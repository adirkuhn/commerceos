package db

import (
	"fmt"
	"log"
	"os"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// maxLogged caps a log line: a read of 10,000 ids once wrote its whole
// statement, 400 KB a request, and pushed every other log out (#300).
const maxLogged = 4 << 10

// slowSQL is the time from which a statement is logged as slow.
const slowSQL = 200 * time.Millisecond

// newLogger is gorm's logger with its default format, at Warn (slow
// statements and errors), without the statements' values (they carry
// customers' data) and no line longer than maxLogged.
func newLogger(w logger.Writer, slow time.Duration) logger.Interface {
	return logger.New(cappedWriter{w}, logger.Config{
		SlowThreshold:             slow,
		LogLevel:                  logger.Warn,
		IgnoreRecordNotFoundError: true,
		ParameterizedQueries:      true,
		Colorful:                  true,
	})
}

// defaultLogger is newLogger to stdout, where gorm logs by default.
func defaultLogger() logger.Interface {
	return newLogger(log.New(os.Stdout, "\r\n", log.LstdFlags), slowSQL)
}

// cappedWriter cuts each line it writes to maxLogged.
type cappedWriter struct{ w logger.Writer }

// colorReset ends a colored line that was cut before its own reset.
const colorReset = "\033[0m"

func (c cappedWriter) Printf(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	if len(line) > maxLogged {
		line = fmt.Sprintf("%s%s ... (%d bytes cut)", line[:maxLogged], colorReset, len(line)-maxLogged)
	}
	c.w.Printf("%s", line)
}

// withoutValues is the Postgres dialector writing a statement out
// (Explain, what gorm logs) with its placeholders, never its values.
// ParameterizedQueries alone does not do it for Raw(...).Scan: Scan logs
// through a recorder of its own that writes the values in.
type withoutValues struct{ *postgres.Dialector }

func (withoutValues) Explain(sql string, _ ...any) string { return sql }

// openGorm opens d (postgres.Open or postgres.New) logging through l,
// without the statements' values.
func openGorm(d gorm.Dialector, l logger.Interface) (*gorm.DB, error) {
	pg, ok := d.(*postgres.Dialector)
	if !ok {
		return nil, fmt.Errorf("db: a Postgres dialector, not %T", d)
	}
	return gorm.Open(withoutValues{pg}, &gorm.Config{Logger: l})
}
