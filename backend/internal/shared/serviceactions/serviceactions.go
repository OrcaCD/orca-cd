package serviceactions

import "time"

// Capability is advertised by agents that can start, restart and stop the
// services of an application.
const Capability = "service-actions"

// The agent spends at most LockWaitTimeout + Timeout on an action, which the
// hub has to outlast when waiting for the result.
const (
	LockWaitTimeout = 30 * time.Second
	Timeout         = 5 * time.Minute
)
