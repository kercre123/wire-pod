package alarms

import "sync/atomic"

var defaultEngine atomic.Pointer[Engine]

// SetDefault publishes the pod's engine so the voice pipeline and the web server can reach it
// without importing each other. Pass nil to withdraw it.
func SetDefault(e *Engine) { defaultEngine.Store(e) }

// Default returns the pod's engine, or nil when alarms are not running.
func Default() *Engine { return defaultEngine.Load() }
