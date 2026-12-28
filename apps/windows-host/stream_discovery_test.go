// SPDX-License-Identifier: MPL-2.0

package main

import (
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/maskarauder/MicDrop/internal/discovery"
)

func TestStreamDiscoveryHonorsSelectionAndExplainsFallback(t *testing.T) {
	ip := net.ParseIP("192.168.1.20")
	key := strings.Repeat("a", 64)
	ui := &desktopStream{Interface: "Wi-Fi"}
	ad := &discovery.Advertisement{Name: "test"}
	unavailable := errors.New("private error")
	for _, tc := range []struct {
		ui      *desktopStream
		adapter string
		err     error
		hint    string
	}{
		{ui, "Wi-Fi", nil, ""},
		{nil, "", nil, ""},
		{ui, "Wi-Fi", discovery.ErrAdapterMismatch, "unique LAN address"},
		{nil, "", discovery.ErrAdapterMismatch, "unique LAN address"},
		{ui, "Wi-Fi", unavailable, "QR or enter this address"},
		{nil, "", unavailable, "QR/manual"},
	} {
		calls := 0
		got, warning := tc.ui.startDiscovery(ip, 9844, key, func(addr net.IP, port int, id, adapter string) (*discovery.Advertisement, error) {
			calls++
			if !ip.Equal(addr) || port != 9844 || key != id || adapter != tc.adapter {
				t.Fatalf("wrong discovery endpoint or adapter %s:%d, %q", addr, port, adapter)
			}
			if tc.err != nil {
				return nil, tc.err
			}
			return ad, nil
		})
		if calls != 1 {
			t.Fatalf("attempted discovery %d times", calls)
		}
		if tc.err == nil {
			if got != ad || warning != "" {
				t.Fatalf("successful discovery returned %v, %q", got, warning)
			}
		} else if got != nil || !strings.Contains(warning, tc.hint) || strings.Contains(warning, tc.err.Error()) {
			t.Fatalf("expected safe hint %q for %v, got %v, %q", tc.hint, tc.err, got, warning)
		}
	}
}
