package hosts

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kwitsch/TinyMacDns/internal/config"
)

var (
	macA = net.HardwareAddr{0, 0, 0, 0, 0, 0xa}
	macB = net.HardwareAddr{0, 0, 0, 0, 0, 0xb}
	ip1  = netip.MustParseAddr("192.168.0.1")
	ip2  = netip.MustParseAddr("192.168.0.2")
)

// fakeStore maps hardware addresses to IP addresses. A key in errs fails.
type fakeStore struct {
	addrs map[string]netip.Addr
	errs  map[string]error
	hang  bool
}

func (s *fakeStore) Lookup(ctx context.Context, mac net.HardwareAddr) (netip.Addr, bool, error) {
	if s.hang {
		<-ctx.Done()

		return netip.Addr{}, false, ctx.Err()
	}

	addr, ok := s.addrs[mac.String()]

	return addr, ok, s.errs[mac.String()]
}

func checkAddr(t *testing.T, d *Directory, name string, want netip.Addr) {
	t.Helper()

	if addr, ok := d.Addr(name); addr != want || ok != want.IsValid() {
		t.Errorf("address of %s: got %v %v, want %v", name, addr, ok, want)
	}
}

func checkName(t *testing.T, d *Directory, addr netip.Addr, want string) {
	t.Helper()

	if name, ok := d.Name(addr); name != want || ok != (want != "") {
		t.Errorf("name of %s: got %q %v, want %q", addr, name, ok, want)
	}
}

func TestRefresh(t *testing.T) {
	t.Parallel()

	store := &fakeStore{addrs: map[string]netip.Addr{macA.String(): ip1}}
	d := New(store, []config.Host{
		{Name: "pc", MACs: []net.HardwareAddr{macA}},
		{Name: "laptop", MACs: []net.HardwareAddr{macB}},
	})

	checkAddr(t, d, "pc", netip.Addr{})

	d.Refresh(t.Context())
	checkAddr(t, d, "pc", ip1)
	checkName(t, d, ip1, "pc")
	checkAddr(t, d, "laptop", netip.Addr{})

	store.addrs[macA.String()] = ip2

	d.Refresh(t.Context())
	checkAddr(t, d, "pc", ip2)
	checkName(t, d, ip2, "pc")
	checkName(t, d, ip1, "")

	clear(store.addrs)
	d.Refresh(t.Context())
	checkAddr(t, d, "pc", netip.Addr{})
	checkName(t, d, ip2, "")
}

func TestFirstMACWins(t *testing.T) {
	t.Parallel()

	store := &fakeStore{addrs: map[string]netip.Addr{macA.String(): ip1, macB.String(): ip2}}
	d := New(store, []config.Host{{Name: "laptop", MACs: []net.HardwareAddr{macB, macA}}})

	d.Refresh(t.Context())
	checkAddr(t, d, "laptop", ip2)

	delete(store.addrs, macB.String())
	d.Refresh(t.Context())
	checkAddr(t, d, "laptop", ip1)
}

// An address moves from one host to another: the entry of the new owner has to survive
// that the old owner disappears.
func TestAddressMovesToAnotherHost(t *testing.T) {
	t.Parallel()

	store := &fakeStore{addrs: map[string]netip.Addr{macB.String(): ip1}}
	d := New(store, []config.Host{
		{Name: "a", MACs: []net.HardwareAddr{macA}},
		{Name: "b", MACs: []net.HardwareAddr{macB}},
	})
	d.Refresh(t.Context())
	checkName(t, d, ip1, "b")

	store.addrs = map[string]netip.Addr{macA.String(): ip1}

	d.Refresh(t.Context())
	checkAddr(t, d, "a", ip1)
	checkAddr(t, d, "b", netip.Addr{})
	checkName(t, d, ip1, "a")
}

func TestSharedAddressHasStableName(t *testing.T) {
	t.Parallel()

	store := &fakeStore{addrs: map[string]netip.Addr{macA.String(): ip1}}
	d := New(store, []config.Host{
		{Name: "web", MACs: []net.HardwareAddr{macA}},
		{Name: "nas", MACs: []net.HardwareAddr{macA}},
		{Name: "print", MACs: []net.HardwareAddr{macA}},
	})

	for range 20 {
		d.Refresh(t.Context())
		checkName(t, d, ip1, "nas")
	}
}

func TestFailedLookupKeepsAddress(t *testing.T) {
	t.Parallel()

	store := &fakeStore{addrs: map[string]netip.Addr{macA.String(): ip1, macB.String(): ip2}}
	d := New(store, []config.Host{
		{Name: "pc", MACs: []net.HardwareAddr{macA}},
		{Name: "laptop", MACs: []net.HardwareAddr{macB}},
	})
	d.Refresh(t.Context())

	clear(store.addrs)
	store.errs = map[string]error{macA.String(): errors.New("connection refused")}

	d.Refresh(t.Context())
	checkAddr(t, d, "pc", ip1)
	checkName(t, d, ip1, "pc")
	checkAddr(t, d, "laptop", netip.Addr{})
}

func TestRefreshEndsWhenStoreHangs(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		d := New(&fakeStore{hang: true}, []config.Host{
			{Name: "pc", MACs: []net.HardwareAddr{macA}},
			{Name: "laptop", MACs: []net.HardwareAddr{macB}},
		})
		start := time.Now()

		d.Refresh(t.Context())

		if took := time.Since(start); took != refreshTimeout {
			t.Errorf("took %s, want %s", took, refreshTimeout)
		}
	})
}
