package upgrade

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/cloudogu/dogu-lib/doguv3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"
)

// upgradeTestDoguFile reads the upgrade file of a version of the upgrade test dogu.
func upgradeTestDoguFile(t *testing.T, version string) string {
	t.Helper()
	file, err := os.ReadFile("../../../testdata/upgrade-testdogu/" + version + "/dogu-upgrade.yaml")
	require.NoError(t, err)
	return string(file)
}

// upgradeTestDoguPath returns the upgrade path the dogu registry derives from the upgrade file of a version of the upgrade test dogu.
func upgradeTestDoguPath(t *testing.T, version string) []doguv3.Upgrade {
	t.Helper()
	var parsed chartUpgrades
	require.NoError(t, yaml.Unmarshal([]byte(upgradeTestDoguFile(t, version)), &parsed))
	upgradePath := make([]doguv3.Upgrade, len(parsed.Upgrades))
	for i, entry := range parsed.Upgrades {
		upgradePath[i] = doguv3.Upgrade{From: entry.From, To: entry.To, IsMigration: entry.IsMigration}
	}
	return upgradePath
}

func TestUpgradeTestDogu_ValidatePath(t *testing.T) {
	tests := []struct {
		installed, target string
		wantErr           string
	}{
		{installed: "2.0.0", target: "3.0.0"},
		{installed: "1.0.0", target: "3.0.0", wantErr: "no upgrade path: upgrade from 1.0.0 to 2.0.0 first"},
		{installed: "2.0.0", target: "3.0.1"},
		{installed: "3.0.0", target: "3.0.1"},
		{installed: "1.0.0", target: "3.0.1", wantErr: "no upgrade path: upgrade from 1.0.0 to 2.0.0 first"},
	}
	for _, tt := range tests {
		t.Run(tt.installed+" to "+tt.target, func(t *testing.T) {
			err := ValidatePath(tt.installed, tt.target, upgradeTestDoguPath(t, tt.target))

			if tt.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			assert.EqualError(t, err, tt.wantErr)
		})
	}
}

func TestUpgradeTestDogu_HelmTimeoutAndScaleSelectors(t *testing.T) {
	tests := []struct {
		installed, target string
		wantTimeout       *metav1.Duration
		wantSelectors     []string
	}{
		{installed: "1.0.0", target: "2.0.0", wantTimeout: &metav1.Duration{Duration: 5 * time.Minute}},
		{installed: "2.0.0", target: "3.0.0", wantTimeout: &metav1.Duration{Duration: 2 * time.Minute}},
		{installed: "2.0.0", target: "3.0.1", wantTimeout: &metav1.Duration{Duration: 2 * time.Minute}, wantSelectors: []string{"k8s.cloudogu.com/dogu.name=upgrade-testdogu"}},
		{installed: "3.0.0", target: "3.0.1"},
	}
	for _, tt := range tests {
		t.Run(tt.installed+" to "+tt.target, func(t *testing.T) {
			change := Change{Kind: Upgrade, Installed: tt.installed, Target: tt.target}
			file := upgradeTestDoguFile(t, tt.target)
			dogu := testDogu(tt.target)

			timeout, err := upgradeTimeout(t, helmOptionsModifier(t, change, file, true), dogu)
			require.NoError(t, err)
			selectors, err := scaleSelectorReader(t, dogu, change, file, true).ScaleSelectors(context.Background(), dogu)
			require.NoError(t, err)

			assert.Equal(t, tt.wantTimeout, timeout)
			if tt.wantSelectors == nil {
				assert.Empty(t, selectors)
				return
			}
			assert.Equal(t, tt.wantSelectors, selectorStrings(selectors))
		})
	}
}
