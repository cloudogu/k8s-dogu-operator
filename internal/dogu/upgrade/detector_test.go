package upgrade

import (
	"context"
	"fmt"
	"testing"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	fluxhelm "github.com/fluxcd/helm-controller/api/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

const testNamespace = "ecosystem"

func testDogu(version string) *v3beta1.Dogu {
	return &v3beta1.Dogu{
		Name: "nexus", Namespace: testNamespace,
		Spec: v3beta1.DoguSpec{Name: "nexus", DoguNamespace: "official", Version: version},
	}
}

func helmRelease(history ...*fluxhelm.Snapshot) *fluxhelm.HelmRelease {
	return &fluxhelm.HelmRelease{
		Name: "nexus", Namespace: testNamespace,
		Status: fluxhelm.HelmReleaseStatus{History: history},
	}
}

func snapshot(revision int, chartVersion, status string) *fluxhelm.Snapshot {
	return &fluxhelm.Snapshot{Version: revision, ChartVersion: chartVersion, Status: status}
}

// detector returns a Detector whose client reads the given objects.
func detector(t *testing.T, objects ...client.Object) *Detector {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, fluxhelm.AddToScheme(scheme))
	return NewDetector(fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build())
}

func detect(t *testing.T, dogu *v3beta1.Dogu, objects ...client.Object) (Change, error) {
	t.Helper()
	return detector(t, objects...).Detect(context.Background(), dogu)
}

func TestDetector_Detect(t *testing.T) {
	t.Run("dogu without HelmRelease is a new installation", func(t *testing.T) {
		change, err := detect(t, testDogu("2.0.0"))

		require.NoError(t, err)
		assert.Equal(t, Change{Kind: NoChange, Target: "2.0.0"}, change)
	})

	t.Run("newer requested version than the deployed chart version is an upgrade", func(t *testing.T) {
		release := helmRelease(snapshot(1, "1.5.0+ebb48ffcdce3", "deployed"))

		change, err := detect(t, testDogu("2.0.0"), release)

		require.NoError(t, err)
		assert.Equal(t, Change{Kind: Upgrade, Installed: "1.5.0", Target: "2.0.0"}, change)
	})

	t.Run("older requested version than the deployed chart version is a downgrade", func(t *testing.T) {
		release := helmRelease(snapshot(1, "2.0.0", "deployed"))

		change, err := detect(t, testDogu("1.5.0"), release)

		require.NoError(t, err)
		assert.Equal(t, Change{Kind: Downgrade, Installed: "2.0.0", Target: "1.5.0"}, change)
	})

	t.Run("requested version with v prefix is compared as semantic version", func(t *testing.T) {
		release := helmRelease(snapshot(1, "1.5.0", "deployed"))

		change, err := detect(t, testDogu("v2.0.0"), release)

		require.NoError(t, err)
		assert.Equal(t, Change{Kind: Upgrade, Installed: "1.5.0", Target: "v2.0.0"}, change)
	})

	t.Run("deployed requested version is no change", func(t *testing.T) {
		release := helmRelease(snapshot(1, "2.0.0", "deployed"))

		change, err := detect(t, testDogu("2.0.0"), release)

		require.NoError(t, err)
		assert.Equal(t, Change{Kind: NoChange, Installed: "2.0.0", Target: "2.0.0"}, change)
	})

	t.Run("HelmRelease without deployed revision is a new installation", func(t *testing.T) {
		release := helmRelease(snapshot(1, "1.5.0", "failed"))

		change, err := detect(t, testDogu("2.0.0"), release)

		require.NoError(t, err)
		assert.Equal(t, Change{Kind: NoChange, Target: "2.0.0"}, change)
	})

	t.Run("failed revisions are ignored for the installed version", func(t *testing.T) {
		release := helmRelease(snapshot(3, "2.0.0", "failed"), snapshot(2, "1.5.0", "deployed"), snapshot(1, "1.0.0", "superseded"))

		change, err := detect(t, testDogu("2.0.0"), release)

		require.NoError(t, err)
		assert.Equal(t, Change{Kind: Upgrade, Installed: "1.5.0", Target: "2.0.0"}, change)
	})

	t.Run("unparsable requested version is an invalid version change", func(t *testing.T) {
		release := helmRelease(snapshot(1, "1.5.0", "deployed"))

		change, err := detect(t, testDogu("two"), release)

		require.NoError(t, err)
		assert.Equal(t, Change{Kind: InvalidVersion, Installed: "1.5.0", Target: "two"}, change)
	})

	t.Run("unparsable but unchanged version is no change", func(t *testing.T) {
		release := helmRelease(snapshot(1, "two", "deployed"))

		change, err := detect(t, testDogu("two"), release)

		require.NoError(t, err)
		assert.Equal(t, Change{Kind: NoChange, Installed: "two", Target: "two"}, change)
	})

	rolloutTests := []struct {
		name               string
		label              string
		history            *fluxhelm.Snapshot
		wantRolloutStarted bool
	}{
		{name: "HelmRelease labelled with the target version", label: "2.0.0", history: snapshot(1, "1.5.0", "deployed"), wantRolloutStarted: true},
		{name: "HelmRelease labelled with the target version but without deployed revision", label: "2.0.0", history: snapshot(1, "2.0.0", "failed"), wantRolloutStarted: true},
		{name: "HelmRelease labelled with the installed version", label: "1.5.0", history: snapshot(1, "1.5.0", "deployed"), wantRolloutStarted: false},
		{name: "HelmRelease without version label", label: "", history: snapshot(1, "1.5.0", "deployed"), wantRolloutStarted: false},
	}
	for _, tt := range rolloutTests {
		t.Run(fmt.Sprintf("rollout started is %t for %s", tt.wantRolloutStarted, tt.name), func(t *testing.T) {
			release := helmRelease(tt.history)
			if tt.label != "" {
				release.Labels = map[string]string{v3beta1.DoguLabelVersion: tt.label}
			}

			change, err := detect(t, testDogu("2.0.0"), release)

			require.NoError(t, err)
			assert.Equal(t, tt.wantRolloutStarted, change.RolloutStarted)
		})
	}
}

func TestDetector_PreparingUpgrade(t *testing.T) {
	tests := []struct {
		name          string
		target        string
		deployed      string
		label         string
		suspend       bool
		wantPreparing bool
	}{
		{name: "unchanged version is not prepared", target: "2.0.0", deployed: "2.0.0", label: "2.0.0", wantPreparing: false},
		{name: "downgrade is not prepared", target: "1.5.0", deployed: "2.0.0", label: "2.0.0", wantPreparing: false},
		{name: "invalid version is not prepared", target: "two", deployed: "1.5.0", label: "1.5.0", wantPreparing: false},
		{name: "upgrade without started rollout is prepared", target: "2.0.0", deployed: "1.5.0", label: "1.5.0", wantPreparing: true},
		{name: "upgrade without started rollout of a suspended release is prepared", target: "2.0.0", deployed: "1.5.0", label: "1.5.0", suspend: true, wantPreparing: true},
		{name: "upgrade with started rollout of a suspended release is prepared", target: "2.0.0", deployed: "1.5.0", label: "2.0.0", suspend: true, wantPreparing: true},
		{name: "upgrade with started rollout of a resumed release is not prepared", target: "2.0.0", deployed: "1.5.0", label: "2.0.0", wantPreparing: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			release := helmRelease(snapshot(1, tt.deployed, "deployed"))
			release.Labels = map[string]string{v3beta1.DoguLabelVersion: tt.label}
			release.Spec.Suspend = tt.suspend

			preparing, err := detector(t, release).PreparingUpgrade(context.Background(), testDogu(tt.target))

			require.NoError(t, err)
			assert.Equal(t, tt.wantPreparing, preparing)
		})
	}

	t.Run("dogu without HelmRelease is not prepared", func(t *testing.T) {
		preparing, err := detector(t).PreparingUpgrade(context.Background(), testDogu("2.0.0"))

		require.NoError(t, err)
		assert.False(t, preparing)
	})

	t.Run("failing HelmRelease read is returned", func(t *testing.T) {
		failingClient := fake.NewClientBuilder().WithInterceptorFuncs(interceptor.Funcs{
			Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
				return assert.AnError
			},
		}).Build()

		_, err := NewDetector(failingClient).PreparingUpgrade(context.Background(), testDogu("2.0.0"))

		assert.ErrorIs(t, err, assert.AnError)
	})
}
