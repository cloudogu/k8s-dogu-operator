package upgrade

import (
	"context"
	"testing"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/values"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// valuesAssemblerFor returns a ValuesAssembler whose base assembles the given values, whose detector reports the given
// change and whose chart of the target version has the given upgrade file.
func valuesAssemblerFor(t *testing.T, dogu *v3beta1.Dogu, base values.Values, change Change, upgradeFile string) *ValuesAssembler {
	t.Helper()
	assembler := newMockValueAssembler(t)
	assembler.EXPECT().Assemble(mock.Anything, dogu, []byte("meta"), []byte("patch")).Return(base, nil)
	detector := NewMockChangeDetector(t)
	detector.EXPECT().Detect(mock.Anything, dogu).Return(change, nil)
	charts := newMockDoguUpgradesReader(t)
	if change.Kind == Upgrade {
		charts.EXPECT().DoguUpgrades(mock.Anything, dogu).Return([]byte(upgradeFile), upgradeFile != "", nil)
	}
	return NewValuesAssembler(assembler, detector, charts)
}

func TestValuesAssembler_Assemble(t *testing.T) {
	t.Run("tells the chart to run its upgrade migration when a mandatory upgrade with migration is due", func(t *testing.T) {
		dogu := testDogu("2.0.0")
		assembler := valuesAssemblerFor(t, dogu, values.Values{"mode": "new"}, outstandingUpgrade, timedUpgradeFile)

		result, err := assembler.Assemble(context.Background(), dogu, []byte("meta"), []byte("patch"))

		require.NoError(t, err)
		assert.Equal(t, values.Values{
			"mode":            "new",
			values.UpgradeKey: values.Values{"isMigration": true, "from": "1.8.0", "to": "2.0.0"},
		}, result)
	})

	noMigrationTests := []struct {
		name        string
		change      Change
		upgradeFile string
	}{
		{name: "installation", change: Change{Kind: NoChange, Target: "2.0.0"}},
		{name: "unchanged version", change: Change{Kind: NoChange, Installed: "2.0.0", Target: "2.0.0"}},
		{name: "downgrade", change: Change{Kind: Downgrade, Installed: "2.5.0", Target: "2.0.0"}},
		{name: "invalid version", change: Change{Kind: InvalidVersion, Installed: "two", Target: "2.0.0"}},
		{name: "mandatory upgrade without migration", change: Change{Kind: Upgrade, Installed: "1.5.0", Target: "1.8.0"}, upgradeFile: timedUpgradeFile},
		{name: "simple upgrade", change: Change{Kind: Upgrade, Installed: "1.8.0", Target: "1.9.0"}, upgradeFile: timedUpgradeFile},
		{name: "chart without upgrade file", change: outstandingUpgrade},
	}
	for _, tt := range noMigrationTests {
		t.Run("tells the chart not to migrate for "+tt.name, func(t *testing.T) {
			dogu := testDogu(tt.change.Target)
			assembler := valuesAssemblerFor(t, dogu, values.Values{}, tt.change, tt.upgradeFile)

			result, err := assembler.Assemble(context.Background(), dogu, []byte("meta"), []byte("patch"))

			require.NoError(t, err)
			assert.Equal(t, values.Values{"isMigration": false, "from": "", "to": ""}, result[values.UpgradeKey])
		})
	}

	t.Run("overrides an upgrade value of the dogu, which the operator owns", func(t *testing.T) {
		dogu := testDogu("2.0.0")
		base := values.Values{values.UpgradeKey: values.Values{"isMigration": true, "from": "0.1.0", "custom": "value"}}
		assembler := valuesAssemblerFor(t, dogu, base, Change{Kind: NoChange, Installed: "2.0.0", Target: "2.0.0"}, "")

		result, err := assembler.Assemble(context.Background(), dogu, []byte("meta"), []byte("patch"))

		require.NoError(t, err)
		assert.Equal(t, values.Values{"isMigration": false, "from": "", "to": ""}, result[values.UpgradeKey])
	})

	t.Run("fails for an invalid upgrade file of the target chart", func(t *testing.T) {
		dogu := testDogu("2.0.0")
		assembler := valuesAssemblerFor(t, dogu, values.Values{}, outstandingUpgrade, "upgrades: [")

		_, err := assembler.Assemble(context.Background(), dogu, []byte("meta"), []byte("patch"))

		assert.ErrorIs(t, err, ErrInvalidDescriptor)
	})

	t.Run("fails if the base values cannot be assembled", func(t *testing.T) {
		dogu := testDogu("2.0.0")
		base := newMockValueAssembler(t)
		base.EXPECT().Assemble(mock.Anything, dogu, []byte("meta"), []byte("patch")).Return(nil, assert.AnError)

		_, err := NewValuesAssembler(base, NewMockChangeDetector(t), newMockDoguUpgradesReader(t)).Assemble(context.Background(), dogu, []byte("meta"), []byte("patch"))

		require.ErrorIs(t, err, assert.AnError)
		assert.ErrorContains(t, err, "failed to assemble values")
	})

	t.Run("fails if the version change cannot be detected", func(t *testing.T) {
		dogu := testDogu("2.0.0")
		base := newMockValueAssembler(t)
		base.EXPECT().Assemble(mock.Anything, dogu, []byte("meta"), []byte("patch")).Return(values.Values{}, nil)
		detector := NewMockChangeDetector(t)
		detector.EXPECT().Detect(mock.Anything, dogu).Return(Change{}, assert.AnError)

		_, err := NewValuesAssembler(base, detector, newMockDoguUpgradesReader(t)).Assemble(context.Background(), dogu, []byte("meta"), []byte("patch"))

		require.ErrorIs(t, err, assert.AnError)
		assert.ErrorContains(t, err, `failed to detect version change of dogu "nexus"`)
	})
}
