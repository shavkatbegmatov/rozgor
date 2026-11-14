package httpx

import (
	"net/netip"
	"testing"
	"time"
)

func TestRateLimiterIPv6Slash64(t *testing.T) {
	l := NewRateLimiter(20, 2)
	now := time.Unix(0, 0)
	l.now = func() time.Time { return now }

	a := netip.MustParseAddr("2001:db8:1:2::1")
	b := netip.MustParseAddr("2001:db8:1:2:ffff:ffff:ffff:fffe") // same /64
	c := netip.MustParseAddr("2001:db8:1:3::1")                  // next /64
	if ok, _ := l.Allow(a); !ok {
		t.Fatal("first")
	}
	if ok, _ := l.Allow(b); !ok {
		t.Fatal("second (burst 2)")
	}
	if ok, _ := l.Allow(b); ok {
		t.Fatal("rotating addresses inside one /64 must share a bucket")
	}
	if ok, _ := l.Allow(c); !ok {
		t.Fatal("a different /64 has its own bucket")
	}
	if l.Len() != 2 {
		t.Fatalf("buckets: %d, want 2", l.Len())
	}

	// IPv4 (and IPv4-mapped IPv6) stay per address.
	for _, s := range []string{"192.0.2.1", "192.0.2.2", "::ffff:192.0.2.3"} {
		if ok, _ := l.Allow(netip.MustParseAddr(s)); !ok {
			t.Fatalf("%s rejected", s)
		}
	}
	if ClientKey(netip.MustParseAddr("::ffff:192.0.2.3")) != netip.MustParsePrefix("192.0.2.3/32") {
		t.Fatal("mapped IPv4 key")
	}
	if ClientKey(netip.MustParseAddr("fe80::1%eth0")) != netip.MustParsePrefix("fe80::/64") {
		t.Fatal("zoned IPv6 key")
	}
}

func TestRateLimiterBucketCap(t *testing.T) {
	l := NewRateLimiter(60, 5).WithMaxBuckets(3)
	now := time.Unix(0, 0)
	l.now = func() time.Time { return now }
	addr := func(i int) netip.Addr { return netip.AddrFrom4([4]byte{10, 0, 0, byte(i)}) }

	for i := 1; i <= 3; i++ {
		if ok, _ := l.Allow(addr(i)); !ok {
			t.Fatalf("client %d rejected", i)
		}
	}
	// Full, and nothing is idle yet: a new client is refused, the map does not grow.
	if ok, wait := l.Allow(addr(4)); ok || wait <= 0 {
		t.Fatalf("new client over the cap: ok=%v wait=%v", ok, wait)
	}
	if l.Len() != 3 {
		t.Fatalf("buckets grew to %d", l.Len())
	}
	// Known clients keep working.
	if ok, _ := l.Allow(addr(2)); !ok {
		t.Fatal("existing client refused at cap")
	}
	// Once old buckets are idle, the sweep on the next new key frees room.
	now = now.Add(time.Hour)
	if ok, _ := l.Allow(addr(5)); !ok {
		t.Fatal("new client refused after idle buckets could be swept")
	}
	if l.Len() != 1 {
		t.Fatalf("buckets after sweep: %d, want 1", l.Len())
	}
}
