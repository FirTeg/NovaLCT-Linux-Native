package transport

import (
	"fmt"
	"io"
	"strings"

	"github.com/novalct-linux/novalct/pkg/mars"
)

// Kind identifies the physical/logical hardware transport type.
type Kind string

const (
	KindDemo       Kind = "demo"
	KindSerial     Kind = "serial"
	KindUSB        Kind = "usb"
	KindLAN        Kind = "tcp"
	KindEthernetL2 Kind = "eth"
)

// Endpoint describes a discovered or user-specified NovaStar connection target.
type Endpoint struct {
	Kind        Kind
	Address     string // e.g. "/dev/ttyUSB0", "192.168.1.10:5200", "/dev/bus/usb/001/005", "enp3s0", "msd300"
	URI         string // e.g. "serial:///dev/ttyUSB0", "tcp://192.168.1.10:5200", "demo://msd300"
	Description string
	VendorID    string
	ProductID   string
	Serial      string
	NovaLikely  bool // True when VID/PID or protocol discovery explicitly matches NovaStar
}

func (e Endpoint) DisplayName() string {
	if e.Description != "" {
		return fmt.Sprintf("[%s] %s — %s", strings.ToUpper(string(e.Kind)), e.Address, e.Description)
	}
	return fmt.Sprintf("[%s] %s", strings.ToUpper(string(e.Kind)), e.Address)
}

// Open opens a Mars 3G byte stream to the given Endpoint.
func Open(ep Endpoint) (io.ReadWriteCloser, error) {
	switch ep.Kind {
	case KindDemo:
		return mars.NewMSD300Simulator(), nil
	case KindSerial:
		return OpenSerial(ep.Address, 115200)
	case KindUSB:
		return OpenUSB(ep.Address)
	case KindLAN:
		return OpenLAN(ep.Address)
	case KindEthernetL2:
		return OpenEthernetL2(ep.Address)
	default:
		return nil, fmt.Errorf("unsupported transport kind: %q", ep.Kind)
	}
}

// OpenURI parses a connection URI or shorthand address and opens the transport.
// Accepted formats:
//   - demo://msd300 (or "demo")
//   - serial:///dev/ttyUSB0 (or "/dev/ttyUSB0")
//   - usb:///dev/bus/usb/001/004 (or "usb://0483:5720")
//   - tcp://192.168.1.10:5200 (or "192.168.1.10")
//   - eth://enp3s0
func OpenURI(raw string) (io.ReadWriteCloser, Endpoint, error) {
	s := strings.TrimSpace(raw)
	switch {
	case s == "" || s == "demo" || strings.HasPrefix(s, "demo://"):
		ep := DemoEndpoint()
		rwc, err := Open(ep)
		return rwc, ep, err
	case strings.HasPrefix(s, "serial://"):
		addr := strings.TrimPrefix(s, "serial://")
		ep := Endpoint{Kind: KindSerial, Address: addr, URI: s, Description: "Serial 115200 8N1"}
		rwc, err := Open(ep)
		return rwc, ep, err
	case strings.HasPrefix(s, "/dev/tty"):
		ep := Endpoint{Kind: KindSerial, Address: s, URI: "serial://" + s, Description: "Serial 115200 8N1"}
		rwc, err := Open(ep)
		return rwc, ep, err
	case strings.HasPrefix(s, "usb://"):
		addr := strings.TrimPrefix(s, "usb://")
		ep := Endpoint{Kind: KindUSB, Address: addr, URI: s, Description: "NovaStar USB BOT (0483:5720)"}
		rwc, err := Open(ep)
		return rwc, ep, err
	case strings.HasPrefix(s, "/dev/bus/usb/"):
		ep := Endpoint{Kind: KindUSB, Address: s, URI: "usb://" + s, Description: "NovaStar USB BOT"}
		rwc, err := Open(ep)
		return rwc, ep, err
	case strings.HasPrefix(s, "tcp://"):
		addr := strings.TrimPrefix(s, "tcp://")
		if !strings.Contains(addr, ":") {
			addr += ":5200"
		}
		ep := Endpoint{Kind: KindLAN, Address: addr, URI: "tcp://" + addr, Description: "Mars TCP LAN"}
		rwc, err := Open(ep)
		return rwc, ep, err
	case strings.HasPrefix(s, "eth://"):
		iface := strings.TrimPrefix(s, "eth://")
		ep := Endpoint{Kind: KindEthernetL2, Address: iface, URI: s, Description: "Raw Ethernet L2"}
		rwc, err := Open(ep)
		return rwc, ep, err
	default:
		// Bare IP[:port] fallback
		addr := s
		if !strings.Contains(addr, ":") {
			addr += ":5200"
		}
		ep := Endpoint{Kind: KindLAN, Address: addr, URI: "tcp://" + addr, Description: "Mars TCP LAN"}
		rwc, err := Open(ep)
		return rwc, ep, err
	}
}

// DemoEndpoint returns the built-in MSD300 wire-level simulator endpoint.
func DemoEndpoint() Endpoint {
	return Endpoint{
		Kind:        KindDemo,
		Address:     "msd300",
		URI:         "demo://msd300",
		Description: "Built-in MSD300 + 4x Receiving Cards Simulator",
		NovaLikely:  true,
	}
}
