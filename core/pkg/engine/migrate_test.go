package engine

import (
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeMigrator struct {
	net.Conn
	n atomic.Int32
}

func (f *fakeMigrator) Migrate(context.Context) error { f.n.Add(1); return nil }

// A change of the device's addresses migrates the connection, once per
// change; no change, no migration.
func TestFollowNetworkMigratesOnChange(t *testing.T) {
	var mu sync.Mutex
	addrs := []string{"192.168.1.5/24"}
	e := &Engine{netAddrs: func() []string { mu.Lock(); defer mu.Unlock(); return addrs }}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m := &fakeMigrator{}
	e.followNetwork(ctx, m)

	time.Sleep(netCheckInterval + 500*time.Millisecond)
	if n := m.n.Load(); n != 0 {
		t.Fatalf("migrated %d times without a change", n)
	}
	mu.Lock()
	addrs = []string{"10.0.0.7/8"} // Wi-Fi to cellular
	mu.Unlock()
	time.Sleep(2 * netCheckInterval)
	if n := m.n.Load(); n != 1 {
		t.Fatalf("migrated %d times after one change, want 1", n)
	}
}
