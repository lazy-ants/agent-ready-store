package netguard

import (
	"errors"
	"net/netip"
	"testing"
)

func TestIsPublic(t *testing.T) {
	tests := []struct {
		ip   string
		want bool
	}{
		{"93.184.216.34", true},
		{"8.8.8.8", true},
		{"1.1.1.1", true},
		{"2606:4700:4700::1111", true},
		{"127.0.0.1", false},
		{"127.255.255.254", false},
		{"::1", false},
		{"10.0.0.1", false},
		{"172.16.5.4", false},
		{"172.31.255.255", false},
		{"192.168.1.1", false},
		{"169.254.169.254", false}, // cloud metadata
		{"fe80::1", false},
		{"fc00::1", false},
		{"fd12:3456::1", false},
		{"0.0.0.0", false},
		{"::", false},
		{"100.64.0.1", false},
		{"198.18.0.5", false},
		{"192.0.2.10", false},
		{"203.0.113.7", false},
		{"240.0.0.1", false},
		{"224.0.0.1", false},
		{"ff02::1", false},
		{"2001:db8::1", false},
		{"64:ff9b::7f00:1", false},
		{"::ffff:127.0.0.1", false}, // IPv4-mapped loopback
		{"::ffff:10.1.2.3", false},  // IPv4-mapped private
		{"::ffff:8.8.8.8", true},    // IPv4-mapped public
	}
	for _, tc := range tests {
		t.Run(tc.ip, func(t *testing.T) {
			if got := IsPublic(netip.MustParseAddr(tc.ip)); got != tc.want {
				t.Fatalf("IsPublic(%s) = %v, want %v", tc.ip, got, tc.want)
			}
		})
	}
}

func TestIsPublicInvalidAddress(t *testing.T) {
	if IsPublic(netip.Addr{}) {
		t.Fatal("the zero Addr must not be public")
	}
}

func TestControlBlocksPrivateDestinations(t *testing.T) {
	ctl := Control(false)
	for _, addr := range []string{"127.0.0.1:80", "[::1]:443", "10.0.0.5:8080", "169.254.169.254:80"} {
		err := ctl("tcp", addr, nil)
		if !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("Control(%q) = %v, want ErrBlockedAddress", addr, err)
		}
	}
}

func TestControlAllowsPublicDestinations(t *testing.T) {
	ctl := Control(false)
	for _, addr := range []string{"93.184.216.34:443", "[2606:4700:4700::1111]:443"} {
		if err := ctl("tcp", addr, nil); err != nil {
			t.Errorf("Control(%q) = %v, want nil", addr, err)
		}
	}
}

func TestControlAllowPrivateDisablesTheGuard(t *testing.T) {
	if err := Control(true)("tcp", "127.0.0.1:80", nil); err != nil {
		t.Fatalf("allowPrivate should accept loopback, got %v", err)
	}
}

func TestControlRejectsUnparseableAddress(t *testing.T) {
	err := Control(false)("tcp", "not-an-address", nil)
	if !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("got %v, want ErrBlockedAddress", err)
	}
}
