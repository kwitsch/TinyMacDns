// Package store reads the ARP table that ArpRedisCollector writes to Redis.
//
// The format is shared with https://github.com/kwitsch/ArpRedisCollector: the
// key is the hardware address in lower case with colons, without a prefix, for
// example 1a:2b:3c:4d:2a:4b. The value is the IPv4 address as text, for example
// 192.168.0.10. A key expires when its host is no longer seen.
package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/kwitsch/TinyMacDns/internal/config"
)

// pingTimeout limits one connection attempt.
const pingTimeout = 10 * time.Second

// Store reads from Redis.
type Store struct {
	client *redis.Client
}

// Connect waits until the server answers, at most for the configured number of attempts.
func Connect(ctx context.Context, cfg config.Redis) (*Store, error) {
	client := redis.NewClient(&redis.Options{
		Addr:     cfg.Address,
		Username: cfg.Username,
		Password: cfg.Password,
		DB:       cfg.Database,
	})

	for attempt := 1; ; attempt++ {
		err := ping(ctx, client)
		if err == nil {
			return &Store{client: client}, nil
		}

		if attempt >= cfg.Attempts || ctx.Err() != nil {
			_ = client.Close()

			return nil, fmt.Errorf("connect to redis: %w", err)
		}

		slog.Warn("redis is not available", "attempt", attempt, "error", err)

		select {
		case <-ctx.Done():
		case <-time.After(cfg.Cooldown):
		}
	}
}

func ping(ctx context.Context, client *redis.Client) error {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()

	return client.Ping(ctx).Err()
}

// Lookup returns the IPv4 address of a hardware address, or false when there is none.
func (s *Store) Lookup(ctx context.Context, mac net.HardwareAddr) (netip.Addr, bool, error) {
	value, err := s.client.Get(ctx, mac.String()).Result()
	if errors.Is(err, redis.Nil) {
		return netip.Addr{}, false, nil
	}

	if err != nil {
		return netip.Addr{}, false, fmt.Errorf("look up %s in redis: %w", mac, err)
	}

	addr, ok := parseIPv4(value)
	if !ok {
		slog.Warn("ignoring value that is not an IPv4 address", "mac", mac.String(), "value", value)

		return netip.Addr{}, false, nil
	}

	return addr, true, nil
}

func parseIPv4(value string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(value)

	return addr, err == nil && addr.Is4()
}

// Close closes the connections to the server.
func (s *Store) Close() error {
	return s.client.Close()
}
