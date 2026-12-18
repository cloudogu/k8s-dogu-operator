package charts

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	chartcommon "helm.sh/helm/v4/pkg/chart/common"
	chartutil "helm.sh/helm/v4/pkg/chart/common/util"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	"helm.sh/helm/v4/pkg/engine"
	releaseutil "helm.sh/helm/v4/pkg/release/v1/util"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/yaml"
)

type probeCluster []runtime.Object

func (objects probeCluster) GetClientFor(apiVersion, kind string) (dynamic.NamespaceableResourceInterface, bool, error) {
	if apiVersion != "apps/v1" || kind != "Deployment" {
		return nil, false, fmt.Errorf("unexpected lookup for %s %s", apiVersion, kind)
	}
	client := fake.NewSimpleDynamicClient(scheme.Scheme, objects...)
	return client.Resource(appsv1.SchemeGroupVersion.WithResource("deployments")), true, nil
}

func TestOperatorTimezoneProbe(t *testing.T) {
	chart, err := loader.LoadDir("../../k8s/helm")
	require.NoError(t, err)
	coreValues := map[string]any{
		"global":        map[string]any{"timezone": "Asia/Kathmandu"},
		"timezoneProbe": map[string]any{"configMap": "core-k8tz-probe", "image": "mirror/kubectl:1", "sha256": "checksum"},
	}

	render := func(t *testing.T, values map[string]any, install bool, objects ...runtime.Object) map[string]string {
		t.Helper()
		release := chartcommon.ReleaseOptions{Name: "k8s-dogu-operator", Namespace: "ecosystem", IsInstall: install, IsUpgrade: !install}
		input, err := chartutil.ToRenderValues(chart, values, release, chartcommon.DefaultCapabilities)
		require.NoError(t, err)
		manifests, err := engine.RenderWithClientProvider(chart, input, probeCluster(objects))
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

	t.Run("an interrupted installation retried as an upgrade still gates the first deployment", func(t *testing.T) {
		other := &appsv1.Deployment{Name: "k8s-dogu-operator-controller-manager", Namespace: "other"}
		manifests := render(t, coreValues, false, other)

		var kinds []string
		for _, manifest := range manifests {
			var resource batchv1.Job
			require.NoError(t, yaml.Unmarshal([]byte(manifest), &resource))
			assert.Equal(t, "pre-upgrade", resource.Annotations["helm.sh/hook"], resource.Kind)
			kinds = append(kinds, resource.Kind)
		}
		assert.ElementsMatch(t, []string{"ServiceAccount", "Role", "RoleBinding", "Job"}, kinds)
	})

	t.Run("an existing deployment does not depend on k8tz even when its pods are down", func(t *testing.T) {
		manager := &appsv1.Deployment{Name: "k8s-dogu-operator-controller-manager", Namespace: "ecosystem"}
		assert.Empty(t, render(t, coreValues, false, manager))
	})

	t.Run("standalone installs and upgrades do not require k8tz", func(t *testing.T) {
		assert.Empty(t, render(t, nil, true))
		assert.Empty(t, render(t, nil, false))
	})
}
