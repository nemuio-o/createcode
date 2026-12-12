package server

import "sync"

type checkpointBeforeIDs struct {
	mu  sync.Mutex
	ids map[string]int64
}
