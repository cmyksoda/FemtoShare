package femtoshare_test

import (
	"testing"
	"time"

	"github.com/cmyksoda/femtoshare/femtoshare"
	"github.com/cmyksoda/femtoshare/testutil"
)

func TestFileLifetime(t *testing.T) {
	for _, tt := range []struct {
		lifetime         femtoshare.FileLifetime
		days             uint16
		years            uint16
		isOnYearBoundary bool
		friendlyName     string
	}{
		{
			lifetime:         femtoshare.NewFileLifetimeInDays(1),
			days:             1,
			years:            0,
			isOnYearBoundary: false,
			friendlyName:     "1 day",
		},
		{
			lifetime:         femtoshare.NewFileLifetimeInDays(7),
			days:             7,
			years:            0,
			isOnYearBoundary: false,
			friendlyName:     "7 days",
		},
		{
			lifetime:         femtoshare.NewFileLifetimeInDays(30),
			days:             30,
			years:            0,
			isOnYearBoundary: false,
			friendlyName:     "30 days",
		},
		{
			lifetime:         femtoshare.NewFileLifetimeInYears(1),
			days:             365,
			years:            1,
			isOnYearBoundary: true,
			friendlyName:     "1 year",
		},
		{
			lifetime:         femtoshare.NewFileLifetimeInDays(366),
			days:             366,
			years:            0,
			isOnYearBoundary: false,
			friendlyName:     "366 days",
		},
		{
			lifetime:         femtoshare.NewFileLifetimeInYears(10),
			days:             3650,
			years:            10,
			isOnYearBoundary: false,
			friendlyName:     "10 years",
		},
		{
			lifetime:         femtoshare.FileLifetimeInfinite,
			isOnYearBoundary: false,
			friendlyName:     "Never",
		},
	} {
		t.Run(tt.friendlyName, func(t *testing.T) {
			if got, want := tt.lifetime.FriendlyName(), tt.friendlyName; got != want {
				t.Errorf("friendlyName=%v, want=%v", got, want)
			}
		})
	}
}

func TestFileLifetimeExpirationFromTime(t *testing.T) {
	for _, tt := range []struct {
		explanation        string
		lifetime           femtoshare.FileLifetime
		now                time.Time
		expirationExpected femtoshare.ExpirationTime
		errExpected        bool
	}{
		{
			explanation:        "a finite lifetime produces an expiration after the starting time",
			lifetime:           femtoshare.NewFileLifetimeInDays(1),
			now:                time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC),
			expirationExpected: testutil.MustCreate(t, femtoshare.NewExpirationTime, time.Date(2024, time.January, 2, 0, 0, 0, 0, time.UTC)),
		},
		{
			explanation:        "an expiration at the FemtoShare epoch is accepted",
			lifetime:           femtoshare.NewFileLifetimeInDays(1),
			now:                time.Date(2022, time.February, 19, 0, 0, 0, 0, time.UTC),
			expirationExpected: testutil.MustCreate(t, femtoshare.NewExpirationTime, time.Date(2022, time.February, 20, 0, 0, 0, 0, time.UTC)),
		},
		{
			explanation: "an expiration before the FemtoShare epoch is rejected",
			lifetime:    femtoshare.NewFileLifetimeInDays(1),
			now:         time.Date(2022, time.February, 18, 0, 0, 0, 0, time.UTC),
			errExpected: true,
		},
		{
			explanation:        "an infinite lifetime preserves the never-expire sentinel",
			lifetime:           femtoshare.FileLifetimeInfinite,
			now:                time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC),
			expirationExpected: femtoshare.NeverExpire,
		},
	} {
		t.Run(tt.explanation, func(t *testing.T) {
			expiration, err := tt.lifetime.ExpirationFromTime(tt.now)
			if got, want := err != nil, tt.errExpected; got != want {
				t.Fatalf("error=%v, want error=%v", err, want)
			}
			if got, want := expiration, tt.expirationExpected; got != want {
				t.Errorf("expiration=%v, want=%v", got, want)
			}
		})
	}
}
