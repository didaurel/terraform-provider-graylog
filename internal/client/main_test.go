package client

import (
	"os"
	"testing"
	"time"
)

// TestMain shortens the retry backoff, so the retry tests run in
// milliseconds instead of waiting the real delays (up to 5s each). The
// retry logic is the same; only the delay values change.
func TestMain(m *testing.M) {
	retryBaseDelay = time.Millisecond
	maxRetryDelay = 5 * time.Millisecond
	os.Exit(m.Run())
}
