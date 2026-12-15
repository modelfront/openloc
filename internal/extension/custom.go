package extension

import (
	"bytes"
	"context"
	"sync"
	"sync/atomic"

	"openloc/internal/logging"
	"openloc/pkg/extsign"
)

// A custom integration is one an owner or admin uploaded: neither
// pre-installed, from the Store nor verified. Dev mode helps its developer
// debug it.

// maxOutputLine caps one logged line of a module's stdout or stderr.
const maxOutputLine = 4 << 10

// CustomSettings are the host's settings for custom integrations.
type CustomSettings struct {
	// DevMode (EXTENSION_DEV_MODE=on) logs a custom module's own error
	// text and its stdout and stderr, and lets it call plain http and hosts
	// without a dot, such as localhost, private addresses included.
	DevMode bool
}

var customSettings atomic.Pointer[CustomSettings]

func init() { ConfigureCustom(CustomSettings{}) }

// ConfigureCustom sets the process's settings for custom integrations.
func ConfigureCustom(s CustomSettings) { customSettings.Store(&s) }

// Custom returns the process's settings for custom integrations.
func Custom() CustomSettings { return *customSettings.Load() }

// Custom reports whether i is a custom integration.
func (i Installed) Custom() bool {
	return !i.Server && !i.Store && i.Row.Tier != extsign.TierVerified
}

// devMode reports whether dev mode applies to c.
func (c Call) devMode() bool { return c.Custom && Custom().DevMode }

// logModuleError logs a custom module's own error text in dev mode, in a
// log line of its own: the error's LogMessage, which error reports also
// carry, never holds it.
func logModuleError(ctx context.Context, c Call, ce *CallError) {
	if !c.devMode() || ce.hostText {
		return
	}
	logging.Info(context.WithoutCancel(ctx), "integration error: "+ce.Msg, "extension-module-error",
		logging.Label("extension_id", c.Manifest.ID), logging.Label("function", c.Function))
}

// outputLog writes a module's stdout or stderr to the log, a line at a time.
type outputLog struct {
	ctx    context.Context
	extID  string
	stream string

	mu  sync.Mutex
	buf []byte
}

func newOutputLog(ctx context.Context, extID, stream string) *outputLog {
	return &outputLog{ctx: context.WithoutCancel(ctx), extID: extID, stream: stream}
}

// Write implements io.Writer.
func (o *outputLog) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.buf = append(o.buf, p...)
	for {
		i := bytes.IndexByte(o.buf, '\n')
		if i < 0 {
			break
		}
		o.emit(o.buf[:i])
		o.buf = o.buf[i+1:]
	}
	if len(o.buf) > maxOutputLine {
		o.emit(o.buf)
		o.buf = nil
	}
	return len(p), nil
}

// flush logs what is left without a final newline.
func (o *outputLog) flush() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.buf) > 0 {
		o.emit(o.buf)
		o.buf = nil
	}
}

func (o *outputLog) emit(line []byte) {
	if len(line) > maxOutputLine {
		line = line[:maxOutputLine]
	}
	logging.Info(o.ctx, "integration output: "+string(line), "extension-module-output",
		logging.Label("extension_id", o.extID), logging.Label("stream", o.stream))
}
