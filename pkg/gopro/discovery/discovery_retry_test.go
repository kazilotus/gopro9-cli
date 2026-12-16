package discovery_test

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kazilotus/gopro9-cli/pkg/gopro/discovery"
	"github.com/kazilotus/gopro9-cli/pkg/gopro/transport"
)

func oneInterface() func() ([]net.Interface, error) {
	return func() ([]net.Interface, error) {
		return []net.Interface{{Index: 1, Name: "en37", Flags: net.FlagUp | net.FlagRunning}}, nil
	}
}

func oneAddr(net.Interface) ([]net.Addr, error) {
	return []net.Addr{&net.IPNet{IP: net.IPv4(172, 24, 135, 54), Mask: net.CIDRMask(24, 32)}}, nil
}

func TestDiscoverRetriesProbeUntilDeadline(t *testing.T) {
	t.Parallel()
	var attempts atomic.Int32
	opts := discovery.Options{
		Interfaces: oneInterface(),
		Addrs:      oneAddr,
		Probe: func(context.Context, transport.Endpoint, time.Duration) (string, error) {
			if attempts.Add(1) < 3 {
				return "", errors.New("timeout: camera still switching modes")
			}
			return "2.0", nil
		},
		ProbeTimeout: 20 * time.Millisecond,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	found, err := discovery.Discover(ctx, opts)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, "2.0", found[0].APIVersion)
	assert.Equal(t, int32(3), attempts.Load())
}

func TestDiscoverWithoutDeadlineProbesOnce(t *testing.T) {
	t.Parallel()
	var attempts atomic.Int32
	opts := discovery.Options{
		Interfaces: oneInterface(),
		Addrs:      oneAddr,
		Probe: func(context.Context, transport.Endpoint, time.Duration) (string, error) {
			attempts.Add(1)
			return "", errors.New("nope")
		},
		ProbeTimeout: 20 * time.Millisecond,
	}
	_, err := discovery.Discover(context.Background(), opts)
	require.ErrorIs(t, err, discovery.ErrNotFound)
	assert.Equal(t, int32(1), attempts.Load())
}

func TestDiscoverGivesUpAtDeadline(t *testing.T) {
	t.Parallel()
	var attempts atomic.Int32
	opts := discovery.Options{
		Interfaces: oneInterface(),
		Addrs:      oneAddr,
		Probe: func(context.Context, transport.Endpoint, time.Duration) (string, error) {
			attempts.Add(1)
			return "", errors.New("nope")
		},
		ProbeTimeout: 20 * time.Millisecond,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := discovery.Discover(ctx, opts)
	require.ErrorIs(t, err, discovery.ErrNotFound)
	assert.Less(t, time.Since(start), 2*time.Second)
	assert.Greater(t, attempts.Load(), int32(1), "should have retried")
}

func TestDiscoverStopsRetryingOtherInterfacesOnceFound(t *testing.T) {
	t.Parallel()
	var dead atomic.Int32
	opts := discovery.Options{
		Interfaces: func() ([]net.Interface, error) {
			return []net.Interface{
				{Index: 1, Name: "en0", Flags: net.FlagUp | net.FlagRunning},
				{Index: 2, Name: "en37", Flags: net.FlagUp | net.FlagRunning},
			}, nil
		},
		Addrs: func(i net.Interface) ([]net.Addr, error) {
			if i.Name == "en0" {
				return []net.Addr{&net.IPNet{IP: net.IPv4(10, 0, 0, 2), Mask: net.CIDRMask(24, 32)}}, nil
			}
			return oneAddr(i)
		},
		Probe: func(_ context.Context, ep transport.Endpoint, _ time.Duration) (string, error) {
			if ep.Host == "172.24.135.51" {
				return "2.0", nil
			}
			dead.Add(1)
			return "", errors.New("no route")
		},
		ProbeTimeout: 20 * time.Millisecond,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	found, err := discovery.Discover(ctx, opts)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Less(t, time.Since(start), 2*time.Second, "must not wait for the dead interface's deadline")
	assert.LessOrEqual(t, dead.Load(), int32(3))
}

func TestDiscoverQueriesMDNSTwiceWhenFirstIsSilent(t *testing.T) {
	t.Parallel()
	var browses atomic.Int32
	opts := discovery.Options{
		Interfaces: oneInterface(),
		Addrs:      oneAddr,
		Probe: func(context.Context, transport.Endpoint, time.Duration) (string, error) {
			return "2.0", nil
		},
		Browse: func(context.Context, time.Duration) ([]discovery.MDNSRecord, error) {
			if browses.Add(1) == 1 {
				return nil, nil
			}
			return []discovery.MDNSRecord{{Address: netip.MustParseAddr("172.24.135.51"), Firmware: "HD9.01.01.72.70", Serial: "C3441326546435"}}, nil
		},
		MDNSTimeout:  50 * time.Millisecond,
		ProbeTimeout: 20 * time.Millisecond,
	}
	found, err := discovery.Discover(context.Background(), opts)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, int32(2), browses.Load())
	assert.Equal(t, "HD9.01.01.72.70", found[0].Firmware)
	assert.Equal(t, "C3441326546435", found[0].Serial)
}
