package server

import "sync"

// checkpointBeforeIDs correlates a tool's before-write checkpoint row with the
// after-write snapshot for the same path. A run's hooks may fire concurrently
// (parallel tools), so both the map and its use are guarded by mu.
type checkpointBeforeIDs struct {
	mu  sync.Mutex
	ids map[string]int64
}
