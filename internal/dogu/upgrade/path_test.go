package upgrade

import (
	"testing"

	"github.com/cloudogu/dogu-lib/doguv3"
	"github.com/stretchr/testify/assert"
)

// adrDescriptor is the upgrade descriptor from the example of ADR-0059.
var adrDescriptor = []doguv3.Upgrade{
	{From: ">=1.0.0 <=1.7.0", To: "1.8.0"},
	{From: ">=1.8.0-0 <2.0.0", To: "2.0.0", IsMigration: true},
}

// mandatoryUpgrades is an upgrade path whose second mandatory upgrade allows every 2.0 patch version as target.
var mandatoryUpgrades = []doguv3.Upgrade{
	{From: "<1.8.0", To: "1.8.0"},
	{From: ">=1.8.0 <2.0.0", To: "~2.0", IsMigration: true},
}

func TestValidatePath(t *testing.T) {
	t.Run("upgrade into the to range of the due mandatory upgrade is valid", func(t *testing.T) {
		err := ValidatePath("1.9.0", "2.0.1", mandatoryUpgrades)

		assert.NoError(t, err)
	})

	t.Run("upgrade without descriptor is valid", func(t *testing.T) {
		err := ValidatePath("1.0.0", "2.0.0", nil)

		assert.NoError(t, err)
	})

	// The examples of the upgrade API documentation for minor, patch and multi-stop upgrades.
	mandatoryUpgradeTests := []struct {
		installed string
		target    string
		wantErr   string
	}{
		{installed: "1.1.0", target: "1.5.0"},
		{installed: "1.1.0", target: "1.9.0", wantErr: "no upgrade path: upgrade from 1.1.0 to 1.8.0 first"},
		{installed: "1.9.0", target: "2.0.1"},
		{installed: "1.9.0", target: "2.1.0", wantErr: "no upgrade path: upgrade from 1.9.0 to a version in ~2.0 first"},
		{installed: "1.1.0", target: "2.0.1", wantErr: "no upgrade path: upgrade from 1.1.0 to 1.8.0 first"},
		{installed: "2.0.0", target: "2.0.1"},
		{installed: "2.0.1", target: "2.1.0"},
	}
	for _, tt := range mandatoryUpgradeTests {
		t.Run("upgrade from "+tt.installed+" to "+tt.target, func(t *testing.T) {
			err := ValidatePath(tt.installed, tt.target, mandatoryUpgrades)

			if tt.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, ErrNoUpgradePath)
			assert.EqualError(t, err, tt.wantErr)
		})
	}

	t.Run("upgrade from a version in no from range is a simple upgrade", func(t *testing.T) {
		err := ValidatePath("0.9.0", "2.0.0", adrDescriptor)

		assert.NoError(t, err)
	})

	t.Run("installed pre-release cannot skip a mandatory upgrade", func(t *testing.T) {
		err := ValidatePath("1.5.0-rc.1", "1.9.0", mandatoryUpgrades)

		assert.EqualError(t, err, "no upgrade path: upgrade from 1.5.0-rc.1 to 1.8.0 first")
	})

	t.Run("pre-release target lies in a to range", func(t *testing.T) {
		err := ValidatePath("1.9.0", "2.0.1-rc.1", mandatoryUpgrades)

		assert.NoError(t, err)
	})

	validTests := []struct {
		name      string
		installed string
		target    string
	}{
		{name: "within the same range", installed: "1.2.0", target: "1.5.0"},
		{name: "to the version of the matching entry", installed: "1.5.0", target: "1.8.0"},
		{name: "from a pre-release within a range that includes pre-releases", installed: "1.8.0-rc.1", target: "2.0.0"},
		{name: "from a version with v prefix", installed: "v1.5.0", target: "1.8.0"},
	}
	for _, tt := range validTests {
		t.Run("upgrade "+tt.name+" is valid", func(t *testing.T) {
			err := ValidatePath(tt.installed, tt.target, adrDescriptor)

			assert.NoError(t, err)
		})
	}

	invalidDescriptorTests := []struct {
		name     string
		upgrades []doguv3.Upgrade
	}{
		{name: "unparsable from range", upgrades: []doguv3.Upgrade{{From: ">=a.b", To: "2.0.0"}}},
		{name: "unparsable to range", upgrades: []doguv3.Upgrade{{From: ">=1.0.0 <2.0.0", To: "two"}}},
		{
			name: "overlapping from ranges",
			upgrades: []doguv3.Upgrade{
				{From: ">=1.0.0 <=1.7.0", To: "1.8.0"},
				{From: ">=1.5.0 <2.0.0", To: "2.0.0"},
			},
		},
	}
	for _, tt := range invalidDescriptorTests {
		t.Run("descriptor with "+tt.name+" is invalid", func(t *testing.T) {
			err := ValidatePath("1.5.0", "2.0.0", tt.upgrades)

			assert.ErrorIs(t, err, ErrInvalidDescriptor)
		})
	}
}
