package rendezvous

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func testConfig() Config {
	return Config{Version: 1, Routes: []Route{{ID: "test", HostToken: NewToken(), ClientToken: NewToken()}}}
}

func TestConfigRejectsUnsafeOrUnboundedConfiguration(t *testing.T) {
	for name, edit := range map[string]func(*Config){
		"version":            func(c *Config) { c.Version = 2 },
		"no routes":          func(c *Config) { c.Routes = nil },
		"many routes":        func(c *Config) { c.Routes = make([]Route, 17) },
		"duplicate identity": func(c *Config) { c.Routes = append(c.Routes, c.Routes[0]) },
		"duplicate token":    func(c *Config) { c.Routes[0].ClientToken = c.Routes[0].HostToken },
		"short token":        func(c *Config) { c.Routes[0].ClientToken = "secret" },
		"token padding":      func(c *Config) { c.Routes[0].HostToken += "=" },
		"path in ID":         func(c *Config) { c.Routes[0].ID = "../private" },
		"TURN secret reuse": func(c *Config) {
			c.TURN = &TURNConfig{URLs: []string{"turn:relay.example:3478?transport=udp"}, SharedSecret: c.Routes[0].HostToken}
		},
		"unexpected STUN query": func(c *Config) { c.STUNURLs = []string{"stun:relay.example:3478?password=secret"} },
		"missing port":          func(c *Config) { c.STUNURLs = []string{"stun:relay.example"} },
		"userinfo": func(c *Config) {
			c.TURN = &TURNConfig{URLs: []string{"turn:user@relay.example:3478?transport=udp"}, SharedSecret: NewToken()}
		},
		"wrong TLS transport": func(c *Config) {
			c.TURN = &TURNConfig{URLs: []string{"turns:relay.example:5349?transport=udp"}, SharedSecret: NewToken()}
		},
		"credential URI": func(c *Config) { c.STUNURLs = []string{"https://relay.example"} },
	} {
		t.Run(name, func(t *testing.T) {
			c := testConfig()
			edit(&c)
			if c.Validate() == nil {
				t.Fatal("accepted invalid configuration")
			}
		})
	}
	c := testConfig()
	c.STUNURLs = []string{"stun:relay.example:3478", "stun:[::1]:3478"}
	c.TURN = &TURNConfig{URLs: []string{"turn:relay.example:3478?transport=udp", "turns:relay.example:5349?transport=tcp"}, SharedSecret: NewToken()}
	b, _ := json.Marshal(c)
	if _, err := DecodeConfig(strings.NewReader(string(b))); err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{string(b) + " {}", `{"version":1,"unknown":"private"}`, strings.Repeat(" ", MaxConfigBytes+1), `{"routes":null}`} {
		if _, err := DecodeConfig(strings.NewReader(b)); err == nil {
			t.Fatal("accepted invalid JSON")
		}
	}
}

func TestICEURLsRejectPortsAndBracketedHostsPhonesCannotParse(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	accepted := []string{
		"stun:relay.example:3478",
		"stun:relay.example:03478",
		"stun:192.0.2.1:3478",
		"stun:192.168.001.1:3478",
		"stun:1:3478",
		"stun:1.2.3.a:3478",
		"stun:[::1]:3478",
		"stun:[2001:db8::1]:03478",
		"turn:relay.example:3478?transport=udp",
		"turns:[::1]:5349?transport=tcp",
	}
	rejected := []string{
		"stun:relay.example:+3478",
		"stun:[::1]:+3478",
		"stun:[192.0.2.1]:3478",
		"stun:[relay.example]:3478",
		"turn:[192.0.2.1]:3478?transport=udp",
		"turns:[192.0.2.1]:5349?transport=tcp",
		"stun:127.1:3478",
		"stun:192.168.1:3478",
		"stun:256.0.0.1:3478",
		"stun:1.2.3.4.5:3478",
		"stun:0x7f.0.0.1:3478",
		"stun:example.123:3478",
		"stun:relay.123:3478",
		"stun:1.example.2:3478",
		"stun:example.1a:3478",
		"turn:127.1:3478?transport=udp",
	}
	check := func(raw string, want bool) {
		t.Helper()
		turn := strings.HasPrefix(raw, "turn:") || strings.HasPrefix(raw, "turns:")
		server := ICEServer{URLs: []string{raw}}
		if turn {
			server.Username = "user"
			server.Credential = "pass"
		}
		cfg := ICEConfiguration{Version: 1, ExpiresAt: now.Add(CredentialLifetime).Unix(), Servers: []ICEServer{server}}
		err := cfg.Validate(now, false)
		if (err == nil) != want {
			t.Fatalf("ICE response %q accepted=%v, want %v (%v)", raw, err == nil, want, err)
		}
		c := testConfig()
		if turn {
			c.TURN = &TURNConfig{URLs: []string{raw}, SharedSecret: NewToken()}
		} else {
			c.STUNURLs = []string{raw}
		}
		if err := c.Validate(); (err == nil) != want {
			t.Fatalf("rendezvous config %q accepted=%v, want %v (%v)", raw, err == nil, want, err)
		}
	}
	for _, raw := range accepted {
		check(raw, true)
	}
	for _, raw := range rejected {
		check(raw, false)
	}
}

func TestBucketRefillDoesNotAccumulateUnboundedCredit(t *testing.T) {
	b := newBucket(2, 1)
	now := timeFixture()
	if !b.allow(now, 2) || b.allow(now, 1) || b.allow(now.Add(time.Second/2), 1) || !b.allow(now.Add(time.Second), 1) {
		t.Fatal("rate boundary failed")
	}
	if b.allow(now.Add(24*time.Hour), 3) {
		t.Fatal("credit exceeded burst")
	}
}
