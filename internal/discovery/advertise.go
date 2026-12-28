// Package discovery publishes address hints, never pairing credentials or trust.
package discovery

import (
	"errors"
	"net"
	"regexp"
	"strings"

	zeroconf "github.com/libp2p/zeroconf/v2"
)

const ServiceType = "_micdrop._tcp"

// ErrAdapterMismatch means the listener's IP is missing, shared, or no longer
// on the selected adapter. A QR code cannot disambiguate an IP address either.
var ErrAdapterMismatch = errors.New("listening address does not have a unique matching adapter")

type Record struct {
	Instance string
	Hostname string
	Address  string
	Port     int
	TXT      []string
}

// RecordFor publishes only the endpoint, versions, and public host-key hint.
func RecordFor(ip net.IP, port int, key string) (Record, error) {
	if ip.To4() == nil || !ip.IsPrivate() || port < 1 || port > 65535 || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(key) {
		return Record{}, errors.New("invalid discovery endpoint or public identity")
	}
	name := "MicDrop-" + key[:12]
	return Record{Instance: name, Hostname: strings.ToLower(name) + ".local.", Address: ip.String(), Port: port,
		TXT: []string{"v=1", "p=3", "id=" + key}}, nil
}

// MatchInterface requires one active owner of ip. The desktop also specifies
// the adapter name. The CLI only has --host and passes an empty name.
func MatchInterface(ip net.IP, selected string, interfaces []net.Interface, addresses func(net.Interface) ([]net.Addr, error)) (net.Interface, error) {
	if ip.To4() == nil || !ip.IsPrivate() {
		return net.Interface{}, ErrAdapterMismatch
	}
	var owner *net.Interface
	for i := range interfaces {
		iface := &interfaces[i]
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := addresses(*iface)
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			candidate, _, err := net.ParseCIDR(addr.String())
			if err != nil || !candidate.Equal(ip) {
				continue
			}
			// TCP binds by IP, and Windows IPv4 multicast can select an
			// interface by address too. Count even non-multicast owners.
			if owner != nil && (owner.Index != iface.Index || owner.Name != iface.Name) {
				return net.Interface{}, ErrAdapterMismatch
			}
			owner = iface
			break
		}
	}
	if owner == nil || (selected != "" && owner.Name != selected) {
		return net.Interface{}, ErrAdapterMismatch
	}
	if owner.Flags&net.FlagMulticast == 0 {
		return net.Interface{}, errors.New("listening adapter does not support multicast")
	}
	return *owner, nil
}

type Advertisement struct {
	server *zeroconf.Server
	Name   string
}

func Start(ip net.IP, port int, key, selected string) (*Advertisement, error) {
	record, err := RecordFor(ip, port, key)
	if err != nil {
		return nil, err
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	iface, err := MatchInterface(ip, selected, interfaces, func(i net.Interface) ([]net.Addr, error) { return i.Addrs() })
	if err != nil {
		return nil, err
	}
	server, err := zeroconf.RegisterProxy(record.Instance, ServiceType, "local", record.Port,
		record.Hostname, []string{record.Address}, record.TXT, []net.Interface{iface}, zeroconf.TTL(120))
	if err != nil {
		return nil, err
	}
	return &Advertisement{server: server, Name: record.Instance}, nil
}

func (a *Advertisement) Close() {
	if a != nil {
		a.server.Shutdown() // Sends goodbye records and waits for the responder to stop.
	}
}
