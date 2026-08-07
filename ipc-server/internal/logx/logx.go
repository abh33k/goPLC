package logx

import (
	"fmt"
	"io"

	"github.com/abheek/goPLC/shared/logging"
)

var L = logging.NewLogger(500)

func SetOutput(output io.Writer) {
	L.SetOutput(output)
}

func Infof(format string, a ...interface{}) {
	L.Log(logging.LevelInfo, fmt.Sprintf(format, a...))
}

func Errorf(format string, a ...interface{}) {
	L.Log(logging.LevelError, fmt.Sprintf(format, a...))
}

func Warnf(format string, a ...interface{}) {
	L.Log(logging.LevelWarn, fmt.Sprintf(format, a...))
}

func Entries() []logging.Entry {
	return L.Entries()
}

func Subscribe() chan logging.Entry {
	return L.Subscribe()
}

func Unsubscribe(ch chan logging.Entry) {
	L.Unsubscribe(ch)
}
