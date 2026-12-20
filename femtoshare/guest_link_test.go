package femtoshare_test

import (
	"testing"
	"time"

	"github.com/cmyksoda/femtoshare/femtoshare"
	"github.com/cmyksoda/femtoshare/testutil"
)

func TestGuestLinkIsActive(t *testing.T) {
	for _, tt := range []struct {
		explanation  string
		now          time.Time
		guestLink    femtoshare.GuestLink
		isActiveWant bool
	}{
		{
			explanation: "a link whose expiration is after the current time should be marked as active",
			now:         time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
			guestLink: femtoshare.GuestLink{
				UrlExpires: testutil.MustCreate(t, femtoshare.NewExpirationTime, time.Date(2025, time.January, 2, 0, 0, 0, 0, time.UTC)),
			},
			isActiveWant: true,
		},
		{
			explanation: "a link whose expiration equals the current time should be marked as inactive",
			now:         time.Date(2025, time.January, 2, 0, 0, 0, 0, time.UTC),
			guestLink: femtoshare.GuestLink{
				UrlExpires: testutil.MustCreate(t, femtoshare.NewExpirationTime, time.Date(2025, time.January, 2, 0, 0, 0, 0, time.UTC)),
			},
			isActiveWant: false,
		},
		{
			explanation: "a link whose expiration is before the current time should be marked as inactive",
			now:         time.Date(2025, time.January, 3, 0, 0, 0, 0, time.UTC),
			guestLink: femtoshare.GuestLink{
				UrlExpires: testutil.MustCreate(t, femtoshare.NewExpirationTime, time.Date(2025, time.January, 2, 0, 0, 0, 0, time.UTC)),
			},
			isActiveWant: false,
		},
		{
			explanation: "an enabled link with neither an expiration time nor an upload count limit should be marked as active",
			now:         time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
			guestLink: femtoshare.GuestLink{
				UrlExpires: femtoshare.NeverExpire,
			},
			isActiveWant: true,
		},
		{
			explanation: "a disabled link should be marked as inactive even if it has neither an expiration time nor an upload count limit",
			now:         time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
			guestLink: femtoshare.GuestLink{
				UrlExpires: femtoshare.NeverExpire,
				IsDisabled: true,
			},
			isActiveWant: false,
		},
		{
			explanation: "a link whose upload count equals its upload limit should be marked as inactive even if it never expires",
			now:         time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
			guestLink: femtoshare.GuestLink{
				UrlExpires:     femtoshare.NeverExpire,
				MaxFileUploads: new(3),
				FilesUploaded:  3,
			},
			isActiveWant: false,
		},
		{
			explanation: "an enabled link with no expiration and an upload count below its upload limit should be marked as active",
			now:         time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
			guestLink: femtoshare.GuestLink{
				UrlExpires:     femtoshare.NeverExpire,
				MaxFileUploads: new(3),
				FilesUploaded:  2,
			},
			isActiveWant: true,
		},
		{
			explanation: "an enabled link with no expiration and an unlimited upload count should be marked as active",
			now:         time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC),
			guestLink: femtoshare.GuestLink{
				UrlExpires:     femtoshare.NeverExpire,
				MaxFileUploads: femtoshare.GuestUploadUnlimitedFileUploads,
			},
			isActiveWant: true,
		},
	} {
		t.Run(tt.explanation, func(t *testing.T) {
			if got, want := tt.guestLink.IsActive(tt.now), tt.isActiveWant; got != want {
				t.Errorf("IsActive()=%v, want=%v", got, want)
			}
		})
	}
}
