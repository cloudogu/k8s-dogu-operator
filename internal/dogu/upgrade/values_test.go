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

// valuesAssemblerFor returns a ValuesAssembler whose base assembles the given values and whose detector reports the given change.
func valuesAssemblerFor(t *testing.T, dogu *v3beta1.Dogu, base values.Values, change Change) *ValuesAssembler {
	t.Helper()
	assembler := newMockValueAssembler(t)
	assembler.EXPECT().Assemble(mock.Anything, dogu, []byte("meta"), []byte("patch")).Return(base, nil)
	detector := NewMockChangeDetector(t)
	detector.EXPECT().Detect(mock.Anything, dogu).Return(change, nil)
	return NewValuesAssembler(assembler, detector)
}

func TestValuesAssembler_Assemble(t *testing.T) {
	t.Run("adds the upgrade config of an upgrade", func(t *testing.T) {
		dogu := testDogu("2.0.0")
		assembler := valuesAssemblerFor(t, dogu, values.Values{"mode": "new"}, Change{Kind: Upgrade, Installed: "1.5.0", Target: "2.0.0"})

		result, err := assembler.Assemble(context.Background(), dogu, []byte("meta"), []byte("patch"))

		require.NoError(t, err)
		assert.Equal(t, values.Values{
			"mode":                  "new",
			values.UpgradeConfigKey: values.Values{"isUpgrade": true, "from": "1.5.0", "to": "2.0.0"},
		}, result)
	})

	noUpgradeTests := map[string]Change{
		"installation":    {Kind: NoChange, Target: "2.0.0"},
		"unchanged":       {Kind: NoChange, Installed: "2.0.0", Target: "2.0.0"},
		"downgrade":       {Kind: Downgrade, Installed: "2.5.0", Target: "2.0.0"},
		"invalid version": {Kind: InvalidVersion, Installed: "two", Target: "2.0.0"},
	}
	for name, change := range noUpgradeTests {
		t.Run("adds an empty upgrade config without upgrade: "+name, func(t *testing.T) {
			dogu := testDogu("2.0.0")
			assembler := valuesAssemblerFor(t, dogu, values.Values{}, change)

			result, err := assembler.Assemble(context.Background(), dogu, []byte("meta"), []byte("patch"))

			require.NoError(t, err)
			assert.Equal(t, values.Values{"isUpgrade": false, "from": "", "to": ""}, result[values.UpgradeConfigKey])
		})
	}

	t.Run("overrides an upgrade config of the dogu, which the operator owns", func(t *testing.T) {
		dogu := testDogu("2.0.0")
		base := values.Values{values.UpgradeConfigKey: values.Values{"isUpgrade": true, "from": "0.1.0", "custom": "value"}}
		assembler := valuesAssemblerFor(t, dogu, base, Change{Kind: NoChange, Installed: "2.0.0", Target: "2.0.0"})

		result, err := assembler.Assemble(context.Background(), dogu, []byte("meta"), []byte("patch"))

		require.NoError(t, err)
		assert.Equal(t, values.Values{"isUpgrade": false, "from": "", "to": ""}, result[values.UpgradeConfigKey])
	})

	t.Run("fails if the base values cannot be assembled", func(t *testing.T) {
		dogu := testDogu("2.0.0")
		base := newMockValueAssembler(t)
		base.EXPECT().Assemble(mock.Anything, dogu, []byte("meta"), []byte("patch")).Return(nil, assert.AnError)

		_, err := NewValuesAssembler(base, NewMockChangeDetector(t)).Assemble(context.Background(), dogu, []byte("meta"), []byte("patch"))

		require.ErrorIs(t, err, assert.AnError)
		assert.ErrorContains(t, err, "failed to assemble values")
	})

	t.Run("fails if the version change cannot be detected", func(t *testing.T) {
		dogu := testDogu("2.0.0")
		base := newMockValueAssembler(t)
		base.EXPECT().Assemble(mock.Anything, dogu, []byte("meta"), []byte("patch")).Return(values.Values{}, nil)
		detector := NewMockChangeDetector(t)
		detector.EXPECT().Detect(mock.Anything, dogu).Return(Change{}, assert.AnError)

		_, err := NewValuesAssembler(base, detector).Assemble(context.Background(), dogu, []byte("meta"), []byte("patch"))

		require.ErrorIs(t, err, assert.AnError)
		assert.ErrorContains(t, err, `failed to detect version change of dogu "nexus"`)
	})
}
