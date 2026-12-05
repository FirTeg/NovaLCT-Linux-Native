package transport

import (
	"context"
	"time"
)

// DiscoverOptions controls which transports are probed during discovery.
type DiscoverOptions struct {
	IncludeDemo       bool
	IncludeEthernetL2 bool
	LANTimeout        time.Duration
}

// DiscoverAll scans Serial (MSD300/FTDI/CP210x), Raw USB (0483:5720), LAN UDP (:3800),
// and optionally Ethernet L2 interfaces and the built-in Demo MSD300 simulator.
func DiscoverAll(ctx context.Context, opts DiscoverOptions) []Endpoint {
	var all []Endpoint

	all = append(all, DiscoverSerial()...)
	all = append(all, DiscoverUSB()...)

	lanWait := opts.LANTimeout
	if lanWait == 0 {
		lanWait = 800 * time.Millisecond
	}
	all = append(all, DiscoverLAN(ctx, lanWait)...)

	if opts.IncludeEthernetL2 {
		all = append(all, DiscoverEthernetL2()...)
	}
	if opts.IncludeDemo {
		all = append(all, DemoEndpoint())
	}
	return all
}
