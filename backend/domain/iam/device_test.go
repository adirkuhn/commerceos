package iam_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
)

func TestDeviceRoleFor_shopRolesKeepTheirRoleASuperAdminIsTheShopsOwner(t *testing.T) {
	for _, r := range []string{"customer_user", "customer_admin", "customer_owner"} {
		got, err := iamDomain.DeviceRoleFor(r, "tenant-1")
		require.NoError(t, err)
		assert.Equal(t, r, got, "a phone never ranks above its sign-in")
	}
	got, err := iamDomain.DeviceRoleFor("super_admin", "tenant-1")
	require.NoError(t, err)
	assert.Equal(t, "customer_owner", got, "a phone never carries super_admin")
}

func TestDeviceRoleFor_failsClosed(t *testing.T) {
	_, err := iamDomain.DeviceRoleFor("super_admin", "")
	assert.ErrorIs(t, err, iamDomain.ErrDeviceShopRequired)
	_, err = iamDomain.DeviceRoleFor("customer_owner", "")
	assert.ErrorIs(t, err, iamDomain.ErrDeviceShopRequired)
	for _, r := range []string{"", "root", "Super_Admin"} {
		_, err := iamDomain.DeviceRoleFor(r, "tenant-1")
		assert.ErrorIs(t, err, iamDomain.ErrDeviceRoleNotAllowed, r)
	}
}

func TestDeviceRoleAllowed_neverSuperAdmin(t *testing.T) {
	assert.False(t, iamDomain.DeviceRoleAllowed("super_admin"))
	assert.False(t, iamDomain.DeviceRoleAllowed(""))
	assert.True(t, iamDomain.DeviceRoleAllowed("customer_owner"))
}

func TestDeviceExpired_onBothSidesOfTheLimit(t *testing.T) {
	now := time.Date(2030, 6, 1, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time { t := now.Add(-d); return &t }
	limit := iamDomain.DeviceUnusedLimit
	cases := map[string]struct {
		created  time.Duration
		lastSeen *time.Time
		want     bool
	}{
		"seen just under the limit":          {limit * 3, ago(limit - time.Second), false},
		"seen exactly 90 days ago is valid":  {limit * 3, ago(limit), false},
		"seen just over the limit":           {limit * 3, ago(limit + time.Second), true},
		"never seen, created under":          {limit - time.Second, nil, false},
		"never seen, created exactly 90d":    {limit, nil, false},
		"never seen, created over":           {limit + time.Second, nil, true},
		"old but in daily use never expires": {limit * 30, ago(time.Hour), false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			d := iamDomain.Device{Role: "customer_owner", CreatedAt: now.Add(-tc.created), LastSeenAt: tc.lastSeen}
			assert.Equal(t, tc.want, d.Expired(now))
		})
	}
	assert.Equal(t, 90*24*time.Hour, limit, "90 days until the owner decides")
}
