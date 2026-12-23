package extension

import (
	"sync"
	"time"
)

// TokenCache holds access tokens in memory until they expire. The zero value
// is ready to use, and it is safe for concurrent use.
type TokenCache[K comparable] struct {
	mu sync.Mutex
	m  map[K]accessToken
}

type accessToken struct {
	value   string
	expires time.Time
}

// Get returns key's token, unless it has none that is still valid.
func (c *TokenCache[K]) Get(key K) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t, ok := c.m[key]
	if !ok || !time.Now().Before(t.expires) {
		return "", false
	}
	return t.value, true
}

// Put saves key's token and drops every expired one.
func (c *TokenCache[K]) Put(key K, token string, expires time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[K]accessToken{}
	}
	now := time.Now()
	for k, old := range c.m {
		if !now.Before(old.expires) {
			delete(c.m, k)
		}
	}
	c.m[key] = accessToken{value: token, expires: expires}
}

func (c *TokenCache[K]) Drop(key K) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.m, key)
}
