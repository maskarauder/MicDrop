package rendezvous

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RemoteConfig belongs to Windows, never to a diagnostics report. Only the
// client role credential is carried in the private phone invitation.
type RemoteConfig struct {
	Version     int    `json:"version"`
	URL         string `json:"url"`
	HostToken   string `json:"host_token"`
	ClientToken string `json:"client_token"`
	ForceRelay  bool   `json:"force_relay"`
}

func validEndpoint(raw string) bool {
	// Phones require the exact lowercase scheme bytes "https://", reject empty
	// or non-empty fragments and queries (Go's url.Parse lowercases schemes and
	// drops empty fragments), and reject percent escapes and whitespace.
	if len(raw) > 512 || !strings.HasPrefix(raw, "https://") || strings.ContainsAny(raw, "\r\n\t #%?") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if u.Port() != "" {
		port, err := strconv.Atoi(u.Port())
		if err != nil || port < 1 || port > 65535 {
			return false
		}
	}
	return u.Scheme == "https" && phoneRemoteHost(u) &&
		u.User == nil && (u.Path == "" || u.Path == "/") && u.RawPath == "" && u.RawQuery == "" &&
		!u.ForceQuery && u.Fragment == ""
}

// phoneRemoteHost accepts only hosts both phone apps can parse from a remote
// invitation. Android follows java.net.URI. The iPhone parser uses the same
// hostname grammar and additionally rejects IPv4 octets with leading zeros.
func phoneRemoteHost(u *url.URL) bool {
	host := u.Hostname()
	if host == "" {
		return false
	}
	if strings.HasPrefix(u.Host, "[") {
		return strings.Contains(host, ":") && !strings.Contains(host, "%") && net.ParseIP(host) != nil
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.To4() != nil && ip.String() == host
	}
	return phoneHostname(host)
}

// phoneHostname matches the Java URI hostname grammar used by both phones:
// labels are ASCII letters, digits, and interior hyphens, and a multi-label
// name ends in a label that starts with a letter. One trailing dot is allowed.
func phoneHostname(host string) bool {
	if host == "" {
		return false
	}
	if strings.HasSuffix(host, ".") {
		host = strings.TrimSuffix(host, ".")
		if host == "" || strings.HasSuffix(host, ".") {
			return false
		}
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "" || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if !asciiLetter(c) && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	if len(labels) > 1 && !asciiLetter(labels[len(labels)-1][0]) {
		return false
	}
	return true
}

func DecodeRemote(r io.Reader) (RemoteConfig, error) {
	var c RemoteConfig
	b, err := io.ReadAll(io.LimitReader(r, 4097))
	if err != nil || len(b) > 4096 {
		return c, errors.New("cannot read remote configuration")
	}
	defer clear(b)
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF || c.Validate() != nil {
		return RemoteConfig{}, errors.New("invalid remote configuration")
	}
	return c, nil
}

func (c RemoteConfig) Validate() error {
	if c.Version != 1 || !validEndpoint(c.URL) || !validToken(c.HostToken) || !validToken(c.ClientToken) || c.HostToken == c.ClientToken {
		return errors.New("remote configuration requires HTTPS and distinct host/client credentials")
	}
	return nil
}

func (c RemoteConfig) Invitation(connection string) string {
	b, _ := json.Marshal(struct {
		URL        string `json:"url"`
		Token      string `json:"token"`
		Connection string `json:"connection"`
		ForceRelay bool   `json:"force_relay"`
	}{c.URL, c.ClientToken, connection, c.ForceRelay})
	return "micdrop://remote/v1/" + base64.RawURLEncoding.EncodeToString(b)
}

// ErrICEClock reports an ICE response that is valid in every respect except that
// its expiry is outside the window this computer accepts. The service stamps
// expires_at with its own time plus CredentialLifetime, so the usual cause is
// that the two clocks disagree: this computer is more than a minute behind the
// service, or about nine minutes or more ahead of it.
var ErrICEClock = errors.New("remote ICE credentials are outside the accepted time window")

// ICECache keeps short-lived credentials off disk and limits issuance across
// reconnects. A failed refresh is never replaced by stale or public defaults.
type ICECache struct {
	mu          sync.Mutex
	config      RemoteConfig
	client      *http.Client
	value       ICEConfiguration
	refreshAt   time.Time
	nextAttempt time.Time
	clock       bool // the last refresh failed with ErrICEClock
	now         func() time.Time
}

func NewICECache(c RemoteConfig, client *http.Client) *ICECache {
	return &ICECache{config: c, client: client, now: time.Now}
}

func (c *ICECache) Get(ctx context.Context) (ICEConfiguration, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.config.Validate(); err != nil {
		return ICEConfiguration{}, err
	}
	clock := c.now
	if clock == nil {
		clock = time.Now
	}
	now := clock()
	if now.Before(c.refreshAt) && now.Add(time.Minute).Unix() < c.value.ExpiresAt &&
		c.value.ExpiresAt <= now.Add(CredentialLifetime+time.Minute).Unix() {
		return c.value, nil
	}
	// Do not revive an expired entry if the clock moves back during a
	// failed refresh. The retry gate is independent of the cached value.
	c.value, c.refreshAt = ICEConfiguration{}, time.Time{}
	if now.Before(c.nextAttempt) {
		if c.clock {
			return ICEConfiguration{}, ErrICEClock
		}
		return ICEConfiguration{}, errors.New("remote ICE configuration temporarily unavailable")
	}
	c.nextAttempt, c.clock = now.Add(30*time.Second), false
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	client := c.client
	if client == nil {
		client = defaultHTTPClient()
	}
	copyClient := *client
	copyClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	r, err := http.NewRequestWithContext(ctx, "GET", strings.TrimSuffix(c.config.URL, "/")+"/v1/ice", nil)
	if err != nil {
		return ICEConfiguration{}, errors.New("invalid remote endpoint")
	}
	r.Header.Set("Authorization", "Bearer "+c.config.HostToken)
	// A network handoff can interrupt the request before or after headers.
	// Allow another attempt within the recovery window, measured from failure.
	transportFailure := func() (ICEConfiguration, error) {
		c.nextAttempt = clock().Add(3 * time.Second)
		return ICEConfiguration{}, errors.New("cannot reach remote ICE service")
	}
	response, err := copyClient.Do(r)
	if err != nil {
		return transportFailure()
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		c.nextAttempt = clock().Add(30 * time.Second)
		return ICEConfiguration{}, errors.New("remote ICE service rejected request")
	}
	// Do returns after headers. The body can consume the rest of the
	// request budget before the credentials are available for use.
	const maxBody = 16384
	b, err := io.ReadAll(io.LimitReader(response.Body, maxBody+1))
	defer clear(b)
	if err != nil && len(b) <= maxBody {
		return transportFailure()
	}
	finished := clock()
	c.nextAttempt = finished.Add(30 * time.Second)
	if len(b) > maxBody {
		return ICEConfiguration{}, errors.New("invalid remote ICE response")
	}
	var value ICEConfiguration
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if d.Decode(&value) != nil || d.Decode(new(any)) != io.EOF {
		return ICEConfiguration{}, errors.New("invalid remote ICE configuration (forced relay requires TURN)")
	}
	if err := value.Validate(finished, c.config.ForceRelay); err != nil {
		if errors.Is(err, ErrICEClock) {
			c.clock = true
			return ICEConfiguration{}, ErrICEClock
		}
		return ICEConfiguration{}, errors.New("invalid remote ICE configuration (forced relay requires TURN)")
	}
	// Retain Go's monotonic readings. A wall-clock correction must not
	// extend the original usable lifetime. Issuance is after request start,
	// so this also keeps a minute in reserve when our clock runs behind.
	usable := time.Duration(value.ExpiresAt-finished.Unix())*time.Second - time.Minute
	c.refreshAt = finished.Add(usable)
	if limit := now.Add(CredentialLifetime - time.Minute); limit.Before(c.refreshAt) {
		c.refreshAt = limit
	}
	c.value = value
	return value, nil
}

func (c ICEConfiguration) Validate(now time.Time, force bool) error {
	invalid := errors.New("invalid ICE configuration")
	// No clock produces an expiry of zero or less; that is a response without one.
	if c.Version != 1 || c.ExpiresAt <= 0 || len(c.Servers) > 8 {
		return invalid
	}
	count, turnCount := 0, 0
	for _, s := range c.Servers {
		if len(s.URLs) == 0 {
			return invalid
		}
		for _, u := range s.URLs {
			count++
			turn := strings.HasPrefix(u, "turn:") || strings.HasPrefix(u, "turns:")
			if !validICEURL(u, turn) {
				return invalid
			}
			if turn {
				turnCount++
				if s.Username == "" || s.Credential == "" || len(s.Username) > 512 || len(s.Credential) > 512 || strings.ContainsAny(s.Username+s.Credential, "\x00\r\n") {
					return invalid
				}
			} else if s.Username != "" || s.Credential != "" {
				return invalid
			}
		}
	}
	if count > 8 || (force && turnCount == 0) {
		return invalid
	}
	// Checked last, so that only a response with nothing else wrong is put down to the clock.
	if c.ExpiresAt <= now.Add(time.Minute).Unix() || c.ExpiresAt > now.Add(CredentialLifetime+time.Minute).Unix() {
		return ErrICEClock
	}
	return nil
}

// Listen presents outbound rendezvous streams to the existing paired TLS/HTTP
// server. No inbound firewall opening or change to audio authorization occurs.
// Closing the listener stops accepting new tunnels without aborting already
// accepted connections (which remain bounded by ctx), so http.Server.Shutdown
// can flush in-flight responses cleanly.
func Listen(ctx context.Context, c RemoteConfig, client *http.Client) (net.Listener, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	acceptCtx, cancel := context.WithCancel(ctx)
	return &remoteListener{connCtx: ctx, acceptCtx: acceptCtx, cancel: cancel, config: c, client: client, slots: make(chan struct{}, MaxConnectionsPerRole), minPollWait: 5 * time.Second}, nil
}

type remoteListener struct {
	connCtx     context.Context
	acceptCtx   context.Context
	cancel      context.CancelFunc
	config      RemoteConfig
	client      *http.Client
	slots       chan struct{}
	minPollWait time.Duration
}

func (l *remoteListener) Accept() (net.Conn, error) {
	select {
	case l.slots <- struct{}{}:
	case <-l.acceptCtx.Done():
		return nil, net.ErrClosed
	}
	delay := time.Second
	for {
		c, err := dial(l.acceptCtx, l.connCtx, l.config.URL, l.config.HostToken, l.client)
		if err == nil {
			return &leasedConn{Conn: c, release: func() { <-l.slots }}, nil
		}
		if l.acceptCtx.Err() != nil {
			<-l.slots
			return nil, net.ErrClosed
		}
		var poll peerUnavailableError
		if errors.As(err, &poll) && l.minPollWait > 0 && poll.waited >= l.minPollWait {
			delay = time.Second
			continue
		}
		timer := time.NewTimer(delay)
		select {
		case <-timer.C:
		case <-l.acceptCtx.Done():
			timer.Stop()
			<-l.slots
			return nil, net.ErrClosed
		}
		delay = min(delay*2, 10*time.Second)
	}
}
func (l *remoteListener) Close() error   { l.cancel(); return nil }
func (l *remoteListener) Addr() net.Addr { return relayAddress{} }

type relayAddress struct{}

func (relayAddress) Network() string { return "rendezvous" }
func (relayAddress) String() string  { return "remote" }

type leasedConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *leasedConn) Close() error { err := c.Conn.Close(); c.once.Do(c.release); return err }
