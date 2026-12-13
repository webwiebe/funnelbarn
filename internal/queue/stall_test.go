package queue_test

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/require"

	"github.com/wiebe-xyz/funnelbarn/internal/metrics"
	"github.com/wiebe-xyz/funnelbarn/internal/queue"
)

func counterValue(t *testing.T, c prometheus.Counter) float64 {
	t.Helper()
	var m dto.Metric
	require.NoError(t, c.Write(&m))
	return m.GetCounter().GetValue()
}

// A Valkey that stalls for a few seconds ends in a result. The client waits up
// to 3s per read, tries again three times, and the URL can still override it.
func TestNewClientSetsStallTolerantTimeouts(t *testing.T) {
	c, err := queue.NewClient("redis://localhost:6379/0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.Close() })
	o := c.Options()
	require.Equal(t, 5*time.Second, o.DialTimeout)
	require.Equal(t, 3*time.Second, o.ReadTimeout)
	require.Equal(t, 3*time.Second, o.WriteTimeout)
	require.Equal(t, 3, o.MaxRetries)
	require.Equal(t, 250*time.Millisecond, o.MinRetryBackoff)
	require.Equal(t, 2*time.Second, o.MaxRetryBackoff)

	c2, err := queue.NewClient("redis://localhost:6379/0?read_timeout=7s&max_retries=1")
	require.NoError(t, err)
	t.Cleanup(func() { _ = c2.Close() })
	require.Equal(t, 7*time.Second, c2.Options().ReadTimeout, "a value in the URL wins")
	require.Equal(t, 1, c2.Options().MaxRetries, "a value in the URL wins")
}

// A call that runs out of time is counted, so the alert threshold can come
// from how often it happens. A call that works is timed and not counted.
func TestPublishCountsTimeouts(t *testing.T) {
	l, _ := newList(t)
	timeouts := metrics.ValkeyTimeouts.WithLabelValues("publish")
	before := counterValue(t, timeouts)

	require.NoError(t, l.Publish(context.Background(), []byte("a")))
	require.Equal(t, before, counterValue(t, timeouts), "a call that works is not a timeout")

	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	time.Sleep(time.Millisecond)
	require.Error(t, l.Publish(ctx, []byte("b")))
	require.Equal(t, before+1, counterValue(t, timeouts))
}
