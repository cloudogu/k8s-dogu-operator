package upgrade

import (
	"context"
	"os"
	"testing"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/labels"
)

const nexusDescriptor = `
upgrades:
  - from: ">=1.0.0 <=1.7.0"
    to: "1.8.0"
  - from: ">=1.8.0 <2.0.0"
    to: "2.0.0"
    isMigration: true
    helmTimeout: 15m
    scaleSelectors:
      - matchLabels:
          app: nexus
      - matchExpressions:
          - key: component
            operator: In
            values: [database, search]
`

var nexusUpgrade = Change{Kind: Upgrade, Installed: "1.8.0", Target: "2.0.0"}

// scaleSelectorReader returns a ScaleSelectorReader that detects the change and reads the descriptor for the dogu.
func scaleSelectorReader(t *testing.T, dogu *v3beta1.Dogu, change Change, descriptor string, found bool) *ScaleSelectorReader {
	t.Helper()
	charts := newMockDoguUpgradesReader(t)
	charts.EXPECT().DoguUpgrades(context.Background(), dogu).Return([]byte(descriptor), found, nil)
	return NewScaleSelectorReader(detectorReturning(t, dogu, change), charts)
}

func selectorStrings(selectors []labels.Selector) []string {
	result := make([]string, 0, len(selectors))
	for _, selector := range selectors {
		result = append(result, selector.String())
	}
	return result
}

func TestScaleSelectorReader_ScaleSelectors(t *testing.T) {
	t.Run("returns the selectors of the entry from the installed to the target version", func(t *testing.T) {
		dogu := testDogu("2.0.0")

		selectors, err := scaleSelectorReader(t, dogu, nexusUpgrade, nexusDescriptor, true).ScaleSelectors(context.Background(), dogu)

		require.NoError(t, err)
		assert.Equal(t, []string{"app=nexus", "component in (database,search)"}, selectorStrings(selectors))
	})

	t.Run("returns the selectors of the upgrade descriptor from the dogu development docs", func(t *testing.T) {
		dogu := testDogu("2.0.0")
		data, err := os.ReadFile("testdata/dogu-upgrade.yaml")
		require.NoError(t, err)

		selectors, err := scaleSelectorReader(t, dogu, nexusUpgrade, string(data), true).ScaleSelectors(context.Background(), dogu)

		require.NoError(t, err)
		assert.Equal(t, []string{"dogu.name=nexus"}, selectorStrings(selectors))
	})

	t.Run("returns the selectors of the mandatory upgrade whose to range contains the target", func(t *testing.T) {
		dogu := testDogu("2.0.1")
		change := Change{Kind: Upgrade, Installed: "1.9.0", Target: "2.0.1"}

		selectors, err := scaleSelectorReader(t, dogu, change, rangedUpgradeFile, true).ScaleSelectors(context.Background(), dogu)

		require.NoError(t, err)
		assert.Equal(t, []string{"dogu.name=nexus"}, selectorStrings(selectors))
	})

	t.Run("returns a selector of all workloads for an empty selector", func(t *testing.T) {
		dogu := testDogu("2.0.0")
		descriptor := "upgrades:\n  - from: \">=1.0.0 <2.0.0\"\n    to: \"2.0.0\"\n    scaleSelectors:\n      - {}"

		selectors, err := scaleSelectorReader(t, dogu, nexusUpgrade, descriptor, true).ScaleSelectors(context.Background(), dogu)

		require.NoError(t, err)
		require.Len(t, selectors, 1)
		assert.True(t, selectors[0].Matches(labels.Set{"app": "anything"}))
	})

	noSelectorTests := []struct {
		name       string
		change     Change
		descriptor string
		found      bool
	}{
		{name: "entry without selectors", change: Change{Kind: Upgrade, Installed: "1.5.0", Target: "1.8.0"}, descriptor: nexusDescriptor, found: true},
		{name: "installed version without entry", change: Change{Kind: Upgrade, Installed: "0.9.0", Target: "1.8.0"}, descriptor: nexusDescriptor, found: true},
		{name: "upgrade within the from range of an entry", change: Change{Kind: Upgrade, Installed: "1.8.0", Target: "1.9.0"}, descriptor: nexusDescriptor, found: true},
		{name: "simple upgrade", change: Change{Kind: Upgrade, Installed: "2.0.0", Target: "2.0.1"}, descriptor: rangedUpgradeFile, found: true},
		{name: "chart without descriptor", change: nexusUpgrade, found: false},
		{name: "empty descriptor", change: nexusUpgrade, descriptor: "", found: true},
	}
	for _, tt := range noSelectorTests {
		t.Run("returns no selectors for "+tt.name, func(t *testing.T) {
			dogu := testDogu(tt.change.Target)

			selectors, err := scaleSelectorReader(t, dogu, tt.change, tt.descriptor, tt.found).ScaleSelectors(context.Background(), dogu)

			require.NoError(t, err)
			assert.Empty(t, selectors)
		})
	}

	invalidTests := []struct {
		name       string
		descriptor string
	}{
		{name: "unparsable descriptor", descriptor: "upgrades: [from: "},
		{name: "invalid from range", descriptor: "upgrades:\n  - from: \">=a.b\"\n    to: \"2.0.0\""},
		{name: "ambiguous entries", descriptor: "upgrades:\n  - from: \">=1.0.0\"\n    to: \"2.0.0\"\n  - from: \">=1.5.0\"\n    to: \"2.0.0\""},
		{name: "invalid selector", descriptor: "upgrades:\n  - from: \">=1.0.0 <2.0.0\"\n    to: \"2.0.0\"\n    scaleSelectors:\n      - matchExpressions:\n          - key: app\n            operator: Near"},
	}
	for _, tt := range invalidTests {
		t.Run("returns an invalid descriptor error for "+tt.name, func(t *testing.T) {
			dogu := testDogu("2.0.0")

			_, err := scaleSelectorReader(t, dogu, nexusUpgrade, tt.descriptor, true).ScaleSelectors(context.Background(), dogu)

			assert.ErrorIs(t, err, ErrInvalidDescriptor)
		})
	}

	t.Run("returns a failing chart read without invalid descriptor", func(t *testing.T) {
		dogu := testDogu("2.0.0")
		charts := newMockDoguUpgradesReader(t)
		charts.EXPECT().DoguUpgrades(context.Background(), dogu).Return(nil, false, assert.AnError)

		_, err := NewScaleSelectorReader(detectorReturning(t, dogu, nexusUpgrade), charts).ScaleSelectors(context.Background(), dogu)

		assert.ErrorIs(t, err, assert.AnError)
		assert.NotErrorIs(t, err, ErrInvalidDescriptor)
	})

	t.Run("returns a failing detection", func(t *testing.T) {
		dogu := testDogu("2.0.0")
		detector := NewMockChangeDetector(t)
		detector.EXPECT().Detect(context.Background(), dogu).Return(Change{}, assert.AnError)

		_, err := NewScaleSelectorReader(detector, newMockDoguUpgradesReader(t)).ScaleSelectors(context.Background(), dogu)

		assert.ErrorIs(t, err, assert.AnError)
	})
}
