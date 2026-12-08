package main

import (
	"errors"
	"testing"

	"github.com/maskarauder/MicDrop/internal/rendezvous"
	"github.com/maskarauder/MicDrop/internal/rtc"
)

func TestDirectICEWorksWithoutServiceButForcedRelayDoesNotBypassIt(t *testing.T) {
	for _, force := range []bool{false, true} {
		calls := 0
		provider := remoteICEProvider(force, func() (rendezvous.ICEConfiguration, error) {
			calls++
			return rendezvous.ICEConfiguration{}, errors.New("service unavailable")
		})
		config, err := provider(true)
		if force {
			if err == nil || calls != 1 {
				t.Fatal("forced relay bypassed credential fetch")
			}
		} else if err != nil || calls != 0 || len(config.Servers) != 0 || config.ForceRelay {
			t.Fatal("LAN fallback depended on remote service")
		}
		before := calls
		if _, err = provider(false); err == nil || calls != before+1 {
			t.Fatal("rendezvous recovery did not refresh remote ICE")
		}
	}
}

func TestClockFailureKeepsItsMeaningAcrossTheAdapter(t *testing.T) {
	provider := remoteICEProvider(true, func() (rendezvous.ICEConfiguration, error) {
		return rendezvous.ICEConfiguration{}, rendezvous.ErrICEClock
	})
	if _, err := provider(false); !errors.Is(err, rtc.ErrICEClock) {
		t.Fatal("clock failure lost between the rendezvous client and WebRTC")
	}
}
