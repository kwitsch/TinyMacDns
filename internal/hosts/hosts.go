// Package hosts keeps the current addresses of the configured hosts.
package hosts

import (
	"context"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"slices"
	"sync/atomic"
	"time"

	"github.com/kwitsch/TinyMacDns/internal/config"
)

// refreshTimeout limits a refresh when Redis does not answer.
const refreshTimeout = 30 * time.Second

// Store finds the IP address of a hardware address. It returns false when there is none.
type Store interface {
	Lookup(ctx context.Context, mac net.HardwareAddr) (netip.Addr, bool, error)
}

// Directory answers lookups while it is refreshed.
type Directory struct {
	store Store
	hosts []config.Host
	table atomic.Pointer[table]
}

// table is never changed after it was published.
type table struct {
	addrs map[string]netip.Addr
	names map[netip.Addr]string
}

// New returns a directory without any address. Refresh fills it.
func New(store Store, hosts []config.Host) *Directory {
	d := &Directory{store: store, hosts: hosts}
	d.table.Store(&table{})

	return d
}

// Addr returns the address of a host. The name is in lower case.
func (d *Directory) Addr(name string) (netip.Addr, bool) {
	addr, ok := d.table.Load().addrs[name]

	return addr, ok
}

// Name returns the host that has the address. If several have it, the first in alphabetical order wins.
func (d *Directory) Name(addr netip.Addr) (string, bool) {
	name, ok := d.table.Load().names[addr]

	return name, ok
}

// Refresh reads the addresses of all hosts. A host that is not in the store
// loses its address. A host whose lookup fails keeps it.
func (d *Directory) Refresh(ctx context.Context) {
	lookupCtx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()

	var (
		addrs   = make(map[string]netip.Addr, len(d.hosts))
		failed  []string
		lastErr error
	)

	for _, host := range d.hosts {
		addr, ok, err := d.lookup(lookupCtx, host)
		if err != nil {
			failed = append(failed, host.Name)
			lastErr = err
			addr, ok = d.Addr(host.Name)
		}

		if ok {
			addrs[host.Name] = addr
		}

		slog.Debug("host refreshed", "host", host.Name, "found", ok, "address", addr)
	}

	// The service is stopping: the lookups failed for that reason.
	if ctx.Err() != nil {
		return
	}

	if lastErr != nil {
		slog.Warn("lookup failed, keeping the last known addresses", "hosts", failed, "error", lastErr)
	}

	d.table.Store(newTable(addrs))
}

// lookup returns the address of the first hardware address that has one.
func (d *Directory) lookup(ctx context.Context, host config.Host) (netip.Addr, bool, error) {
	for _, mac := range host.MACs {
		addr, ok, err := d.store.Lookup(ctx, mac)
		if ok || err != nil {
			return addr, ok, err
		}
	}

	return netip.Addr{}, false, nil
}

func newTable(addrs map[string]netip.Addr) *table {
	names := make(map[netip.Addr]string, len(addrs))

	for _, name := range slices.Sorted(maps.Keys(addrs)) {
		if _, taken := names[addrs[name]]; !taken {
			names[addrs[name]] = name
		}
	}

	return &table{addrs: addrs, names: names}
}
