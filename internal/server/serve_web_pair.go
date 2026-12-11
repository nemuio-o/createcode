package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"sync"
	"time"
)

const (
	pairingTTL = 5 * time.Minute
	pairingMax = 8
)

type pairingEntry struct {
	hash    string
	expires time.Time
}

// pairingStore keeps single-use pairing tokens. Only sha256(token) is stored, so
// the raw token exists only in the URL given to the operator.
type pairingStore struct {
	mu      sync.Mutex
	now     func() time.Time
	entries []pairingEntry
}

func newPairingStore() *pairingStore {
	return &pairingStore{now: time.Now}
}

func (p *pairingStore) currentTime() time.Time {
	if p.now != nil {
		return p.now()
	}
	return time.Now()
}

// Issue creates a token with a five-minute TTL and returns its expiry. At most
// pairingMax tokens are outstanding; the oldest is dropped first.
func (p *pairingStore) Issue() (string, time.Time, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", time.Time{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	now := p.currentTime()
	expires := now.Add(pairingTTL)
	sum := sha256.Sum256([]byte(token))

	p.mu.Lock()
	p.pruneLocked(now)
	if len(p.entries) >= pairingMax {
		p.entries = p.entries[len(p.entries)-pairingMax+1:]
	}
	p.entries = append(p.entries, pairingEntry{hash: hex.EncodeToString(sum[:]), expires: expires})
	p.mu.Unlock()
	return token, expires, nil
}

// Consume burns a token atomically. It reports false for unknown, expired or
// already used tokens.
func (p *pairingStore) Consume(token string) bool {
	if token == "" {
		return false
	}
	sum := sha256.Sum256([]byte(token))
	hash := hex.EncodeToString(sum[:])
	now := p.currentTime()

	p.mu.Lock()
	defer p.mu.Unlock()
	p.pruneLocked(now)
	for i, entry := range p.entries {
		if subtle.ConstantTimeCompare([]byte(entry.hash), []byte(hash)) == 1 {
			p.entries = append(p.entries[:i], p.entries[i+1:]...)
			return true
		}
	}
	return false
}

// Len reports the number of outstanding tokens after pruning expired entries.
func (p *pairingStore) Len() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pruneLocked(p.currentTime())
	return len(p.entries)
}

func (p *pairingStore) pruneLocked(now time.Time) {
	kept := p.entries[:0]
	for _, entry := range p.entries {
		if entry.expires.After(now) {
			kept = append(kept, entry)
		}
	}
	p.entries = kept
}
