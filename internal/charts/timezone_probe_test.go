package charts

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	chartcommon "helm.sh/helm/v4/pkg/chart/common"
	chartutil "helm.sh/helm/v4/pkg/chart/common/util"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	"helm.sh/helm/v4/pkg/engine"
	releaseutil "helm.sh/helm/v4/pkg/release/v1/util"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"
)

func TestOperatorTimezoneProbe(t *testing.T) {
	chart, err := loader.LoadDir("../../k8s/helm")
	require.NoError(t, err)
	coreValues := map[string]any{
		"global":        map[string]any{"timezone": "Asia/Kathmandu"},
		"timezoneProbe": map[string]any{"configMap": "core-k8tz-probe", "image": "mirror/kubectl:1", "sha256": "checksum"},
	}

	render := func(t *testing.T, values map[string]any, install bool) map[string]string {
		t.Helper()
		release := chartcommon.ReleaseOptions{Name: "k8s-dogu-operator", Namespace: "ecosystem", IsInstall: install, IsUpgrade: !install}
		input, err := chartutil.ToRenderValues(chart, values, release, chartcommon.DefaultCapabilities)
		require.NoError(t, err)
		manifests, err := engine.Render(chart, input)
		require.NoError(t, err)
		return releaseutil.SplitManifests(manifests["k8s-dogu-operator/templates/timezone-probe.yaml"])
	}

	t.Run("Core installation checks admission before deploying the operator", func(t *testing.T) {
		for _, manifest := range render(t, coreValues, true) {
			var job batchv1.Job
			require.NoError(t, yaml.Unmarshal([]byte(manifest), &job))
			if job.Kind != "Job" {
				continue
			}

			assert.Equal(t, "pre-install", job.Annotations["helm.sh/hook"])
			pod := job.Spec.Template.Spec
			require.Len(t, pod.Volumes, 1)
			require.NotNil(t, pod.Volumes[0].ConfigMap)
			require.Len(t, pod.Containers, 1)
			assert.Equal(t, "core-k8tz-probe", pod.Volumes[0].ConfigMap.Name)
			assert.Equal(t, "mirror/kubectl:1", pod.Containers[0].Image)
			assert.Contains(t, pod.Containers[0].Env, corev1.EnvVar{Name: "PROBE_SHA256", Value: "checksum"})
			assert.Contains(t, pod.Containers[0].Env, corev1.EnvVar{Name: "EXPECTED_TIMEZONE", Value: "Asia/Kathmandu"})
			return
		}
		t.Fatal("missing admission probe Job")
	})

	t.Run("upgrades and standalone installs do not require k8tz", func(t *testing.T) {
		assert.Empty(t, render(t, coreValues, false))
		assert.Empty(t, render(t, nil, true))
	})
}
