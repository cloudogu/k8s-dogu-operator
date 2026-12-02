package upgrade

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

var outstandingUpgrade = Change{Kind: Upgrade, Installed: "1.8.0", Target: "2.0.0"}

const timedUpgradeFile = `
upgrades:
  - from: ">=1.0.0 <=1.7.0"
    to: "1.8.0"
  - from: ">=1.8.0 <2.0.0"
    to: "2.0.0"
    isMigration: true
    helmTimeout: 15m
    scaleSelectors:
      - matchLabels:
          dogu.name: nexus
`

func helmOptionsReader(t *testing.T, change Change, file string, found bool) *HelmOptionsReader {
	t.Helper()
	detector := NewMockChangeDetector(t)
	detector.EXPECT().Detect(mock.Anything, mock.Anything).Return(change, nil)
	charts := newMockDoguUpgradesReader(t)
	if change.Kind == Upgrade {
		charts.EXPECT().DoguUpgrades(mock.Anything, mock.Anything).Return([]byte(file), found, nil)
	}
	return NewHelmOptionsReader(detector, charts)
}

func TestHelmOptionsReader_HelmOptions(t *testing.T) {
	t.Run("uses the helm timeout of the entry the upgrade follows", func(t *testing.T) {
		options, err := helmOptionsReader(t, outstandingUpgrade, timedUpgradeFile, true).HelmOptions(context.Background(), testDogu("2.0.0"))

		require.NoError(t, err)
		assert.Equal(t, HelmOptions{Timeout: 15 * time.Minute}, options)
	})

	noOptionsTests := []struct {
		name   string
		change Change
		file   string
		found  bool
	}{
		{name: "without upgrade", change: Change{Kind: NoChange, Installed: "2.0.0", Target: "2.0.0"}},
		{name: "for a chart without upgrade file", change: outstandingUpgrade},
		{name: "for a chart without upgrade path", change: outstandingUpgrade, file: "upgrades: []", found: true},
		{name: "if the upgrade follows no entry", change: Change{Kind: Upgrade, Installed: "2.0.0", Target: "2.1.0"}, file: timedUpgradeFile, found: true},
		{name: "if the entry has no helm timeout", change: Change{Kind: Upgrade, Installed: "1.5.0", Target: "1.8.0"}, file: timedUpgradeFile, found: true},
		{name: "for an upgrade within the from range of an entry", change: Change{Kind: Upgrade, Installed: "1.8.0", Target: "1.9.0"}, file: timedUpgradeFile, found: true},
	}
	for _, tt := range noOptionsTests {
		t.Run("has no options "+tt.name, func(t *testing.T) {
			options, err := helmOptionsReader(t, tt.change, tt.file, tt.found).HelmOptions(context.Background(), testDogu("2.0.0"))

			require.NoError(t, err)
			assert.Equal(t, HelmOptions{}, options)
		})
	}

	invalidFileTests := []struct {
		name      string
		file      string
		wantError string
	}{
		{name: "unparsable file", file: "upgrades: [", wantError: "failed to parse dogu-upgrade.yaml"},
		{name: "invalid from range", file: "upgrades: [{from: 'one', to: '2.0.0'}]", wantError: `failed to parse from range "one"`},
		{name: "ambiguous from ranges", file: "upgrades: [{from: '>=1.0.0 <2.0.0', to: '2.0.0'}, {from: '>=1.5.0 <2.0.0', to: '2.0.0'}]", wantError: "matches the from ranges"},
		{name: "invalid helm timeout", file: "upgrades: [{from: '>=1.0.0 <2.0.0', to: '2.0.0', helmTimeout: 'soon'}]", wantError: `invalid helmTimeout "soon"`},
	}
	for _, tt := range invalidFileTests {
		t.Run("fails for an "+tt.name, func(t *testing.T) {
			_, err := helmOptionsReader(t, outstandingUpgrade, tt.file, true).HelmOptions(context.Background(), testDogu("2.0.0"))

			require.ErrorContains(t, err, tt.wantError)
			assert.ErrorIs(t, err, ErrInvalidDescriptor)
		})
	}

	t.Run("fails if the version change cannot be detected", func(t *testing.T) {
		detector := NewMockChangeDetector(t)
		detector.EXPECT().Detect(mock.Anything, mock.Anything).Return(Change{}, assert.AnError)

		_, err := NewHelmOptionsReader(detector, newMockDoguUpgradesReader(t)).HelmOptions(context.Background(), testDogu("2.0.0"))

		require.ErrorIs(t, err, assert.AnError)
	})

	t.Run("fails if the upgrade file cannot be read", func(t *testing.T) {
		detector := NewMockChangeDetector(t)
		detector.EXPECT().Detect(mock.Anything, mock.Anything).Return(outstandingUpgrade, nil)
		charts := newMockDoguUpgradesReader(t)
		charts.EXPECT().DoguUpgrades(mock.Anything, mock.Anything).Return(nil, false, assert.AnError)

		_, err := NewHelmOptionsReader(detector, charts).HelmOptions(context.Background(), testDogu("2.0.0"))

		require.ErrorIs(t, err, assert.AnError)
		assert.NotErrorIs(t, err, ErrInvalidDescriptor)
	})
}
