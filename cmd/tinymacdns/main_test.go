package main

import (
	"context"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/miekg/dns"
)

func freeAddr(t *testing.T) string {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	return l.Addr().String()
}

// query returns the first answer, or an empty string when there is none.
func query(addr, name string, qtype uint16) string {
	reply, err := dns.Exchange(new(dns.Msg).SetQuestion(name, qtype), addr)
	if err != nil {
		return err.Error()
	}

	if len(reply.Answer) == 0 {
		return ""
	}

	return dns.Field(reply.Answer[0], 1)
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()

	for deadline := time.Now().Add(10 * time.Second); !done(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timeout: %s", what)
		}
	}
}

func TestRun(t *testing.T) {
	t.Parallel()

	srv := miniredis.RunT(t)
	if err := srv.Set("1a:2b:3c:4d:2a:4b", "192.168.0.10"); err != nil {
		t.Fatal(err)
	}

	ctx, stop := context.WithCancel(t.Context())
	defer stop()

	addr := freeAddr(t)
	code := make(chan int, 1)

	go func() {
		c, err := run(ctx, []string{
			"TMD_REDIS_ADDRESS=" + srv.Addr(),
			"TMD_REDIS_INTERVALL=50ms",
			"TMD_HOSTS_ExamplePC1_MAC_1=1A-2B-3C-4D-2A-4B",
		}, filepath.Join(t.TempDir(), "missing"), addr)
		if err != nil {
			t.Error(err)
		}

		code <- c
	}()

	waitFor(t, "server starts", func() bool { return query(addr, "examplepc1.", dns.TypeA) == "192.168.0.10" })

	if name := query(addr, "10.0.168.192.in-addr.arpa.", dns.TypePTR); name != "examplepc1." {
		t.Errorf("PTR: got %q", name)
	}

	if err := srv.Set("1a:2b:3c:4d:2a:4b", "192.168.0.11"); err != nil {
		t.Fatal(err)
	}

	waitFor(t, "new address is served", func() bool { return query(addr, "examplepc1.", dns.TypeA) == "192.168.0.11" })
	stop()

	select {
	case c := <-code:
		if c != exitOK {
			t.Errorf("exit code %d", c)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still running")
	}
}

func TestExitCodes(t *testing.T) {
	t.Parallel()

	srv := miniredis.RunT(t)

	used, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	// The parallel subtests outlive this function, so a defer would free the port too early.
	t.Cleanup(func() { _ = used.Close() })

	failing := miniredis.RunT(t)
	failing.SetError("LOADING server is starting")

	for name, test := range map[string]struct {
		environ []string
		want    int
	}{
		"configuration": {[]string{"TMD_REDIS_COOLDOWN=5"}, exitConfig},
		"redis":         {[]string{"TMD_REDIS_ADDRESS=" + failing.Addr(), "TMD_REDIS_ATTEMPTS=1"}, exitRedis},
		"server":        {[]string{"TMD_REDIS_ADDRESS=" + srv.Addr()}, exitServer},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			code, err := run(t.Context(), test.environ, filepath.Join(t.TempDir(), "missing"), used.Addr().String())
			if code != test.want || err == nil {
				t.Errorf("got %d %v, want %d", code, err, test.want)
			}
		})
	}
}
