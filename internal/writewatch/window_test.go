package writewatch

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestWindowLogsTheLongestWaitOfAPeriodAndStartsAgain(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	w := window{since: start}

	w.add(context.Background(), 3*time.Second, start.Add(time.Minute))
	w.add(context.Background(), time.Second, start.Add(2*time.Minute))
	assert.Empty(t, buf.String())
	w.add(context.Background(), 2*time.Second, start.Add(reportEvery))

	assert.Contains(t, buf.String(), `msg="write connection waits" longest=3s tries=3`)
	assert.Equal(t, window{since: start.Add(reportEvery)}, w)
}
