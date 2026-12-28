package store

import (
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"

	"github.com/kwitsch/TinyMacDns/internal/config"
)

func connect(t *testing.T, srv *miniredis.Miniredis) *Store {
	t.Helper()

	s, err := Connect(t.Context(), config.Redis{Address: srv.Addr(), Attempts: 1})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = s.Close() })

	return s
}

// The keys and values are the format of ArpRedisCollector. They are written out here on
// purpose: a change of this test means that the two services no longer fit together.
func TestFormatOfArpRedisCollector(t *testing.T) {
	t.Parallel()

	srv := miniredis.RunT(t)
	if err := srv.Set("1a:2b:3c:4d:2a:4b", "192.168.0.10"); err != nil {
		t.Fatal(err)
	}

	s := connect(t, srv)

	// However the address is written in the configuration, it finds the key.
	for _, text := range []string{"1a:2b:3c:4d:2a:4b", "1A:2B:3C:4D:2A:4B", "1a-2b-3c-4d-2a-4b", "1a2b.3c4d.2a4b"} {
		mac, err := net.ParseMAC(text)
		if err != nil {
			t.Fatal(err)
		}

		addr, ok, err := s.Lookup(t.Context(), mac)
		if want := netip.MustParseAddr("192.168.0.10"); addr != want || !ok || err != nil {
			t.Errorf("%s: got %v %v %v, want %v", text, addr, ok, err, want)
		}
	}
}

func TestLookupWithoutUsableValue(t *testing.T) {
	t.Parallel()

	srv := miniredis.RunT(t)
	s := connect(t, srv)
	mac := net.HardwareAddr{0, 0, 0, 0, 0, 1}

	if _, ok, err := s.Lookup(t.Context(), mac); ok || err != nil {
		t.Errorf("missing key: got %v %v", ok, err)
	}

	for _, value := range []string{"", "a.b.c.d", "192.168.0", "fe80::1"} {
		if err := srv.Set("00:00:00:00:00:01", value); err != nil {
			t.Fatal(err)
		}

		if addr, ok, err := s.Lookup(t.Context(), mac); ok || err != nil {
			t.Errorf("value %q: got %v %v %v", value, addr, ok, err)
		}
	}

	srv.SetError("LOADING server is starting")

	if _, ok, err := s.Lookup(t.Context(), mac); ok || err == nil {
		t.Errorf("failing server: got %v %v", ok, err)
	}
}

func TestConnectUsesCredentialsAndDatabase(t *testing.T) {
	t.Parallel()

	srv := miniredis.RunT(t)
	srv.RequireUserAuth("user", "secret")

	if err := srv.DB(3).Set("00:00:00:00:00:01", "192.168.0.1"); err != nil {
		t.Fatal(err)
	}

	cfg := config.Redis{Address: srv.Addr(), Username: "user", Password: "secret", Database: 3, Attempts: 1}

	s, err := Connect(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()

	if _, ok, err := s.Lookup(t.Context(), net.HardwareAddr{0, 0, 0, 0, 0, 1}); !ok || err != nil {
		t.Errorf("got %v %v", ok, err)
	}

	cfg.Password = "wrong"
	if _, err := Connect(t.Context(), cfg); err == nil {
		t.Error("connected with a wrong password")
	}
}

// The attempts and the cooldown give Redis the time to start.
func TestConnectWaitsForServer(t *testing.T) {
	t.Parallel()

	srv := miniredis.RunT(t)
	// Not LOADING: the Redis client repeats a command after that by itself.
	srv.SetError("ERR not ready")

	const cooldown = 300 * time.Millisecond

	cfg := config.Redis{Address: srv.Addr(), Attempts: 2, Cooldown: cooldown}
	start := time.Now()

	if _, err := Connect(t.Context(), cfg); err == nil {
		t.Error("connected to a server that is not ready")
	}

	if took := time.Since(start); took < cooldown {
		t.Errorf("gave up after %s, before the cooldown of %s", took, cooldown)
	}

	cfg.Attempts = 100

	time.AfterFunc(cooldown, func() { srv.SetError("") })

	s, err := Connect(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}

	_ = s.Close()
}
