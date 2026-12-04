package upgrade

import (
	"context"
	"testing"
	"time"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	fluxhelm "github.com/fluxcd/helm-controller/api/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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

// rangedUpgradeFile allows every 2.0 patch version as target of its mandatory upgrade with migration.
const rangedUpgradeFile = `
upgrades:
  - from: "<1.8.0"
    to: "1.8.0"
  - from: ">=1.8.0 <2.0.0"
    to: "~2.0"
    isMigration: true
    helmTimeout: 15m
    scaleSelectors:
      - matchLabels:
          dogu.name: nexus
`

func helmOptionsModifier(t *testing.T, change Change, file string, found bool) *HelmOptionsModifier {
	t.Helper()
	detector := NewMockChangeDetector(t)
	detector.EXPECT().Detect(mock.Anything, mock.Anything).Return(change, nil)
	charts := newMockDoguUpgradesReader(t)
	if change.Kind == Upgrade {
		charts.EXPECT().DoguUpgrades(mock.Anything, mock.Anything).Return([]byte(file), found, nil)
	}
	return NewHelmOptionsModifier(detector, charts)
}

// upgradeTimeout modifies a HelmRelease as built for the dogu and returns the upgrade timeout it ends up with.
func upgradeTimeout(t *testing.T, modifier *HelmOptionsModifier, dogu *v3beta1.Dogu) (*metav1.Duration, error) {
	t.Helper()
	release := &fluxhelm.HelmRelease{Spec: fluxhelm.HelmReleaseSpec{Upgrade: &fluxhelm.Upgrade{}}}
	err := modifier.Modify(context.Background(), dogu, release)
	return release.Spec.Upgrade.Timeout, err
}

func TestHelmOptionsModifier_Modify(t *testing.T) {
	t.Run("uses the helm timeout of the entry the upgrade follows", func(t *testing.T) {
		timeout, err := upgradeTimeout(t, helmOptionsModifier(t, outstandingUpgrade, timedUpgradeFile, true), testDogu("2.0.0"))

		require.NoError(t, err)
		assert.Equal(t, &metav1.Duration{Duration: 15 * time.Minute}, timeout)
	})

	t.Run("uses the helm timeout of the mandatory upgrade whose to range contains the target", func(t *testing.T) {
		change := Change{Kind: Upgrade, Installed: "1.9.0", Target: "2.0.1"}

		timeout, err := upgradeTimeout(t, helmOptionsModifier(t, change, rangedUpgradeFile, true), testDogu("2.0.1"))

		require.NoError(t, err)
		assert.Equal(t, &metav1.Duration{Duration: 15 * time.Minute}, timeout)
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
		{name: "for a simple upgrade from a version in no from range", change: Change{Kind: Upgrade, Installed: "2.0.0", Target: "2.0.1"}, file: rangedUpgradeFile, found: true},
		{name: "for a target beyond the to range", change: Change{Kind: Upgrade, Installed: "1.9.0", Target: "2.1.0"}, file: rangedUpgradeFile, found: true},
	}
	for _, tt := range noOptionsTests {
		t.Run("leaves the default timeout "+tt.name, func(t *testing.T) {
			timeout, err := upgradeTimeout(t, helmOptionsModifier(t, tt.change, tt.file, tt.found), testDogu("2.0.0"))

			require.NoError(t, err)
			assert.Nil(t, timeout)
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
			_, err := upgradeTimeout(t, helmOptionsModifier(t, outstandingUpgrade, tt.file, true), testDogu("2.0.0"))

			require.ErrorContains(t, err, tt.wantError)
			assert.ErrorContains(t, err, "failed to read the helm options of the upgrade")
			assert.ErrorIs(t, err, ErrInvalidDescriptor)
		})
	}

	t.Run("fails if the version change cannot be detected", func(t *testing.T) {
		detector := NewMockChangeDetector(t)
		detector.EXPECT().Detect(mock.Anything, mock.Anything).Return(Change{}, assert.AnError)

		_, err := upgradeTimeout(t, NewHelmOptionsModifier(detector, newMockDoguUpgradesReader(t)), testDogu("2.0.0"))

		require.ErrorIs(t, err, assert.AnError)
	})

	t.Run("fails if the upgrade file cannot be read", func(t *testing.T) {
		detector := NewMockChangeDetector(t)
		detector.EXPECT().Detect(mock.Anything, mock.Anything).Return(outstandingUpgrade, nil)
		charts := newMockDoguUpgradesReader(t)
		charts.EXPECT().DoguUpgrades(mock.Anything, mock.Anything).Return(nil, false, assert.AnError)

		_, err := upgradeTimeout(t, NewHelmOptionsModifier(detector, charts), testDogu("2.0.0"))

		require.ErrorIs(t, err, assert.AnError)
		assert.NotErrorIs(t, err, ErrInvalidDescriptor)
	})
}
