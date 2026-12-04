package observability

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/go-redis/redis/v8"
)

const (
	idleSessionKeyPrefix  = "langfuse:session:idle:"
	idleSessionTimeout    = 200 * time.Millisecond
	maxMemoryIdleSessions = 10000
)

var idleSessionCounter atomic.Uint64

type idleSessionEntry struct {
	id        string
	expiresAt time.Time
}

// idleSessionBackend is the small Redis surface used by the idle-window
// resolver. Tests inject fakes; production uses redisIdleBackend.
type idleSessionBackend interface {
	Get(ctx context.Context, key string) (string, error)
	SetNX(ctx context.Context, key, value string, ttl time.Duration) (bool, error)
	Expire(ctx context.Context, key string, ttl time.Duration) error
}

type redisIdleBackend struct {
	client *redis.Client
}

func (b redisIdleBackend) Get(ctx context.Context, key string) (string, error) {
	return b.client.Get(ctx, key).Result()
}

func (b redisIdleBackend) SetNX(ctx context.Context, key, value string, ttl time.Duration) (bool, error) {
	return b.client.SetNX(ctx, key, value, ttl).Result()
}

func (b redisIdleBackend) Expire(ctx context.Context, key string, ttl time.Duration) error {
	return b.client.Expire(ctx, key, ttl).Err()
}

type idleSessionStore struct {
	mu         sync.Mutex
	entries    map[string]idleSessionEntry
	backend    func() idleSessionBackend
	now        func() time.Time
	maxEntries int
}

func newIdleSessionStore(backend func() idleSessionBackend, now func() time.Time, maxEntries int) *idleSessionStore {
	if now == nil {
		now = time.Now
	}
	if maxEntries <= 0 {
		maxEntries = maxMemoryIdleSessions
	}
	return &idleSessionStore{
		entries:    make(map[string]idleSessionEntry),
		backend:    backend,
		now:        now,
		maxEntries: maxEntries,
	}
}

func defaultIdleBackend() idleSessionBackend {
	if !common.RedisEnabled || common.RDB == nil {
		return nil
	}
	return redisIdleBackend{client: common.RDB}
}

var defaultIdleSessions = newIdleSessionStore(defaultIdleBackend, time.Now, maxMemoryIdleSessions)

// idleSessionID resolves the activity-window session for one user. Redis is
// preferred; any error falls back to in-process state so tracing never blocks
// the request.
func idleSessionID(userID, minutes int) string {
	return defaultIdleSessions.resolve(userID, minutes)
}

func (s *idleSessionStore) resolve(userID, minutes int) string {
	if userID <= 0 || minutes <= 0 {
		return ""
	}
	ttl := time.Duration(minutes) * time.Minute
	key := idleSessionKey(userID)
	if s.backend != nil {
		if backend := s.backend(); backend != nil {
			if id := s.resolveRedis(backend, key, userID, ttl); id != "" {
				return id
			}
		}
	}
	return s.resolveMemory(key, userID, ttl)
}

func (s *idleSessionStore) resolveRedis(backend idleSessionBackend, key string, userID int, ttl time.Duration) string {
	ctx, cancel := context.WithTimeout(context.Background(), idleSessionTimeout)
	defer cancel()
	if id, err := backend.Get(ctx, key); err == nil && id != "" {
		_ = backend.Expire(ctx, key, ttl)
		return id
	}
	id := generateIdleSessionID(userID, s.now())
	created, err := backend.SetNX(ctx, key, id, ttl)
	if err != nil {
		return ""
	}
	if created {
		return id
	}
	existing, err := backend.Get(ctx, key)
	if err != nil || existing == "" {
		return ""
	}
	return existing
}

func (s *idleSessionStore) resolveMemory(key string, userID int, ttl time.Duration) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if entry, ok := s.entries[key]; ok && now.Before(entry.expiresAt) {
		entry.expiresAt = now.Add(ttl)
		s.entries[key] = entry
		return entry.id
	}
	s.evictLocked(now)
	id := generateIdleSessionID(userID, now)
	s.entries[key] = idleSessionEntry{id: id, expiresAt: now.Add(ttl)}
	return id
}

func (s *idleSessionStore) evictLocked(now time.Time) {
	for key, entry := range s.entries {
		if !now.Before(entry.expiresAt) {
			delete(s.entries, key)
		}
	}
	for len(s.entries) >= s.maxEntries {
		var oldestKey string
		var oldest time.Time
		for key, entry := range s.entries {
			if oldestKey == "" || entry.expiresAt.Before(oldest) {
				oldestKey = key
				oldest = entry.expiresAt
			}
		}
		if oldestKey == "" {
			return
		}
		delete(s.entries, oldestKey)
	}
}

func idleSessionKey(userID int) string {
	return idleSessionKeyPrefix + idleSessionNamespace() + ":" + strconv.Itoa(userID)
}

func idleSessionNamespace() string {
	cfg := GlobalConfig()
	sum := sha256.Sum256([]byte(cfg.BaseURL + "\x00" + cfg.PublicKey))
	return hex.EncodeToString(sum[:4])
}

func generateIdleSessionID(userID int, now time.Time) string {
	var random [4]byte
	if _, err := rand.Read(random[:]); err != nil {
		return fmt.Sprintf("auto-idle-%d-%d-%d", userID, now.Unix(), idleSessionCounter.Add(1))
	}
	return fmt.Sprintf("auto-idle-%d-%d-%s", userID, now.Unix(), hex.EncodeToString(random[:]))
}
