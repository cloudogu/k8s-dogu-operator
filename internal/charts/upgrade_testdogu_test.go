package charts

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	chartcommon "helm.sh/helm/v4/pkg/chart/common"
	chartutil "helm.sh/helm/v4/pkg/chart/common/util"
	chartLoader "helm.sh/helm/v4/pkg/chart/v2/loader"
	"helm.sh/helm/v4/pkg/engine"
)

const upgradeTestDoguDir = "../../testdata/upgrade-testdogu/"

// renderUpgradeTestDogu renders the templates of a version of the upgrade test dogu, keyed by their file name.
func renderUpgradeTestDogu(t *testing.T, version string, values map[string]any) map[string]string {
	t.Helper()
	chart, err := chartLoader.LoadDir(upgradeTestDoguDir + version)
	require.NoError(t, err)
	merged, err := chartutil.CoalesceValues(chart, values)
	require.NoError(t, err)
	require.NoError(t, chartutil.ValidateAgainstSchema(chart, merged), "the values satisfy the strict schema of the chart")
	renderValues, err := chartutil.ToRenderValues(chart, values, chartcommon.ReleaseOptions{Name: "upgrade-testdogu", Namespace: "ecosystem", IsUpgrade: true}, chartcommon.DefaultCapabilities)
	require.NoError(t, err)
	rendered, err := engine.Render(chart, renderValues)
	require.NoError(t, err)

	byFile := map[string]string{}
	for name, content := range rendered {
		byFile[name[strings.LastIndex(name, "/")+1:]] = strings.TrimSpace(content)
	}
	return byFile
}

func TestUpgradeTestDogu(t *testing.T) {
	t.Run("renders the pre-upgrade hook with the versions of an upgrade migration", func(t *testing.T) {
		rendered := renderUpgradeTestDogu(t, "2.0.0", map[string]any{
			"upgrade": map[string]any{"isMigration": true, "from": "1.0.0", "to": "2.0.0"},
		})

		hook := rendered["pre-upgrade-job.yaml"]
		assert.Contains(t, hook, "helm.sh/hook: pre-upgrade")
		assert.Contains(t, hook, "from 1.0.0 to 2.0.0")
	})

	t.Run("does not render the pre-upgrade hook without upgrade migration", func(t *testing.T) {
		rendered := renderUpgradeTestDogu(t, "2.0.0", map[string]any{
			"upgrade": map[string]any{"isMigration": false, "from": "", "to": ""},
		})

		assert.Empty(t, rendered["pre-upgrade-job.yaml"])
		assert.NotEmpty(t, rendered["deployment.yaml"])
	})

	t.Run("renders a pre-upgrade hook that succeeds by default", func(t *testing.T) {
		rendered := renderUpgradeTestDogu(t, "3.0.0", map[string]any{
			"upgrade": map[string]any{"isMigration": true, "from": "2.0.0", "to": "3.0.0"},
		})

		hook := rendered["pre-upgrade-job.yaml"]
		assert.Contains(t, hook, "from 2.0.0 to 3.0.0")
		assert.Contains(t, hook, "sleep 0\n")
		assert.NotContains(t, hook, "exit 1")
	})

	t.Run("renders a failing and slow pre-upgrade hook when switched on", func(t *testing.T) {
		rendered := renderUpgradeTestDogu(t, "3.0.0", map[string]any{
			"upgrade":     map[string]any{"isMigration": true, "from": "2.0.0", "to": "3.0.0"},
			"upgradeTest": map[string]any{"failPreUpgradeHook": true, "preUpgradeHookSeconds": 180},
		})

		hook := rendered["pre-upgrade-job.yaml"]
		assert.Contains(t, hook, "sleep 180\n")
		assert.Contains(t, hook, "exit 1")
	})

	t.Run("renders the pre-upgrade hook of the mandatory upgrade to a version of its to range", func(t *testing.T) {
		rendered := renderUpgradeTestDogu(t, "3.0.1", map[string]any{
			"upgrade": map[string]any{"isMigration": true, "from": "2.0.0", "to": "3.0.1"},
		})

		assert.Contains(t, rendered["pre-upgrade-job.yaml"], "from 2.0.0 to 3.0.1")
	})

	t.Run("does not render the pre-upgrade hook for a simple upgrade", func(t *testing.T) {
		rendered := renderUpgradeTestDogu(t, "3.0.1", map[string]any{
			"upgrade": map[string]any{"isMigration": false, "from": "", "to": ""},
		})

		assert.Empty(t, rendered["pre-upgrade-job.yaml"])
		assert.NotEmpty(t, rendered["deployment.yaml"])
	})

	// The dogu registry renders the chart without values to derive the dogu descriptor.
	for _, version := range []string{"1.0.0", "2.0.0", "3.0.0", "3.0.1"} {
		t.Run("renders version "+version+" without values, as the dogu registry does", func(t *testing.T) {
			rendered := renderUpgradeTestDogu(t, version, map[string]any{})

			assert.NotEmpty(t, rendered["deployment.yaml"])
			assert.Empty(t, rendered["pre-upgrade-job.yaml"])
		})
	}

	t.Run("declares itself as v3 dogu for the dogu registry", func(t *testing.T) {
		for _, version := range []string{"1.0.0", "2.0.0", "3.0.0", "3.0.1"} {
			chart, err := chartLoader.LoadDir(upgradeTestDoguDir + version)
			require.NoError(t, err)
			assert.Equal(t, "v3", chart.Metadata.Annotations["dogu.cloudogu.com/api-version"])
			assert.Equal(t, version, chart.Metadata.Version)
		}
	})
}
