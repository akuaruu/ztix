package cache

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisConfig berasal dari REDIS_URL dan REDIS_KEY_PREFIX.
type RedisConfig struct {
	// URL berformat redis://[user:password@]host:port/db atau rediss:// untuk TLS.
	URL string
	// KeyPrefix memisahkan kunci ZTix bila satu Redis dipakai bersama.
	KeyPrefix string
	// RequireTLS menolak URL redis:// (tanpa TLS). config.Load mengisinya
	// true di production kecuali Redis berada di localhost.
	RequireTLS bool
}

// breakerOpen adalah lama Redis dilewati setelah galat jaringan. Selama itu
// semua permintaan langsung ke database tanpa menunggu timeout Redis.
const breakerOpen = 5 * time.Second

// schemaVersion masuk ke setiap kunci cache. Naikkan bila bentuk nilai yang
// di-cache berubah, agar instance lama dan baru tidak saling membaca format
// yang berbeda saat deploy bergulir.
const schemaVersion = "v1:"

// Redis adalah Store dan rate limiter bersama di atas go-redis.
type Redis struct {
	rdb       *redis.Client
	prefix    string
	openUntil atomic.Int64
	now       func() time.Time
}

// NewRedis membuat klien tanpa langsung terhubung. Pakai Ping untuk
// memeriksa koneksi saat start.
func NewRedis(cfg RedisConfig) (*Redis, error) {
	opt, err := redis.ParseURL(cfg.URL)
	if err != nil {
		// Galat ParseURL bisa memuat URL lengkap beserta password.
		return nil, errors.New("REDIS_URL tidak valid, gunakan redis://host:port/db atau rediss://host:port/db")
	}
	if cfg.RequireTLS && opt.TLSConfig == nil {
		return nil, errors.New("REDIS_URL wajib memakai rediss:// (TLS) untuk Redis di luar localhost pada production")
	}
	if opt.TLSConfig != nil {
		opt.TLSConfig.MinVersion = tls.VersionTLS12
	}
	// Timeout pendek: cache yang lambat lebih buruk daripada tanpa cache.
	opt.DialTimeout = 2 * time.Second
	opt.ReadTimeout = 500 * time.Millisecond
	opt.WriteTimeout = 500 * time.Millisecond
	opt.PoolTimeout = time.Second
	opt.MaxRetries = 1
	// RESP2 dan tanpa CLIENT SETINFO agar cocok dengan Redis lama, Valkey,
	// dan layanan terkelola seperti Upstash.
	opt.Protocol = 2
	opt.DisableIndentity = true
	prefix := cfg.KeyPrefix
	if prefix == "" {
		prefix = "ztix:"
	}
	return &Redis{rdb: redis.NewClient(opt), prefix: prefix, now: time.Now}, nil
}

func (r *Redis) Ping(ctx context.Context) error { return r.rdb.Ping(ctx).Err() }

func (r *Redis) Close() error { return r.rdb.Close() }

func (r *Redis) key(k string) string { return r.prefix + schemaVersion + k }

// guard menolak operasi selama circuit breaker terbuka.
func (r *Redis) guard() error {
	if r.now().UnixNano() < r.openUntil.Load() {
		return ErrUnavailable
	}
	return nil
}

// observe membuka circuit breaker bila galatnya berasal dari Redis atau
// jaringan, bukan dari request yang dibatalkan pemanggil.
func (r *Redis) observe(ctx context.Context, err error) error {
	if err == nil || errors.Is(err, redis.Nil) {
		return err
	}
	if ctx.Err() == nil {
		r.openUntil.Store(r.now().Add(breakerOpen).UnixNano())
	}
	return fmt.Errorf("redis: %w", err)
}

func (r *Redis) Get(ctx context.Context, key string) ([]byte, error) {
	if err := r.guard(); err != nil {
		return nil, err
	}
	v, err := r.rdb.Get(ctx, r.key(key)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, ErrMiss
	}
	return v, r.observe(ctx, err)
}

func (r *Redis) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	if err := r.guard(); err != nil {
		return err
	}
	return r.observe(ctx, r.rdb.Set(ctx, r.key(key), val, ttl).Err())
}

// Del menghapus kunci satu per satu dalam satu pipeline, agar tetap jalan di
// Redis Cluster walau kuncinya berada di slot berbeda.
func (r *Redis) Del(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	if err := r.guard(); err != nil {
		return err
	}
	_, err := r.rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
		for _, k := range keys {
			p.Del(ctx, r.key(k))
		}
		return nil
	})
	return r.observe(ctx, err)
}

func (r *Redis) AddToSet(ctx context.Context, set, member string, ttl time.Duration) error {
	if err := r.guard(); err != nil {
		return err
	}
	_, err := r.rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
		p.SAdd(ctx, r.key(set), member)
		p.Expire(ctx, r.key(set), ttl)
		return nil
	})
	return r.observe(ctx, err)
}

func (r *Redis) TakeSet(ctx context.Context, set string) ([]string, error) {
	if err := r.guard(); err != nil {
		return nil, err
	}
	var members *redis.StringSliceCmd
	_, err := r.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
		members = p.SMembers(ctx, r.key(set))
		p.Del(ctx, r.key(set))
		return nil
	})
	if err := r.observe(ctx, err); err != nil {
		return nil, err
	}
	return members.Val(), nil
}

// tokenBucket adalah token bucket atomik. Waktu diambil dari jam server Redis
// (TIME) agar beberapa instance dengan jam berbeda tetap berbagi bucket yang
// sama. Umur kunci sama dengan waktu bucket terisi penuh lagi.
var tokenBucket = redis.NewScript(`
local rate = tonumber(ARGV[1])
local burst = tonumber(ARGV[2])
local t = redis.call('TIME')
local now = tonumber(t[1]) + tonumber(t[2]) / 1000000
local b = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
local tokens = tonumber(b[1])
local ts = tonumber(b[2])
if tokens == nil or ts == nil then
  tokens = burst
  ts = now
end
tokens = math.min(burst, tokens + math.max(0, now - ts) * rate)
local allowed = 0
if tokens >= 1 then
  tokens = tokens - 1
  allowed = 1
end
redis.call('HSET', KEYS[1], 'tokens', tostring(tokens), 'ts', tostring(now))
redis.call('PEXPIRE', KEYS[1], math.ceil(burst / rate * 1000) + 1000)
return allowed
`)

// Allow mengambil satu token dari bucket name+key yang dipakai bersama semua
// instance. Kunci asli (IP atau ID pengguna) di-hash agar alamat IP tidak
// tersimpan apa adanya di Redis.
func (r *Redis) Allow(ctx context.Context, name, key string, perSecond float64, burst int) (bool, error) {
	if err := r.guard(); err != nil {
		return false, err
	}
	sum := sha256.Sum256([]byte(key))
	k := r.prefix + "rl:" + name + ":" + hex.EncodeToString(sum[:16])
	n, err := tokenBucket.Run(ctx, r.rdb, []string{k},
		strconv.FormatFloat(perSecond, 'g', -1, 64), burst).Int()
	if err := r.observe(ctx, err); err != nil {
		return false, err
	}
	return n == 1, nil
}
