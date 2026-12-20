package testutil

import (
	"testing"
	"time"

	"github.com/cmyksoda/femtoshare/femtoshare"
)

// MustCreateExpirationTime constructs an expiration or fails the test.
func MustCreateExpirationTime(t testing.TB, raw time.Time) femtoshare.ExpirationTime {
	t.Helper()
	return MustCreate(t, femtoshare.NewExpirationTime, raw)
}

// MustParseExpirationTime parses an RFC3339 expiration or fails the test.
func MustParseExpirationTime(t testing.TB, raw string) femtoshare.ExpirationTime {
	t.Helper()
	parseTimestamp := func(raw string) (time.Time, error) {
		return time.Parse(time.RFC3339, raw)
	}
	timestamp := MustCreate(t, parseTimestamp, raw)
	return MustCreateExpirationTime(t, timestamp)
}
