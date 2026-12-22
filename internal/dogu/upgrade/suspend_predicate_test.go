package upgrade

import (
	"context"
	"testing"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/suspension"
	fluxhelm "github.com/fluxcd/helm-controller/api/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func suspendPredicate(t *testing.T, objects ...client.Object) *SuspendPredicate {
	t.Helper()
	scheme := runtime.NewScheme()
	require.NoError(t, fluxhelm.AddToScheme(scheme))
	return NewSuspendPredicate(NewDetector(fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()))
}

// releaseRequesting returns a HelmRelease that deployed the installed version and requests the given version.
func releaseRequesting(installed, requested string) *fluxhelm.HelmRelease {
	release := deployed(installed)
	release.Labels = map[string]string{v3beta1.DoguLabelVersion: requested}
	return release
}

func TestSuspendPredicate_ShouldSuspend(t *testing.T) {
	t.Run("suspends an upgrade the HelmRelease does not request yet", func(t *testing.T) {
		decision, err := suspendPredicate(t, releaseRequesting("1.5.0", "1.5.0")).ShouldSuspend(context.Background(), testDogu("2.0.0"))

		require.NoError(t, err)
		assert.Equal(t, suspension.Decision{
			Suspend: true,
			Reason:  v3beta1.ReasonUpgradeInProgress,
			Message: "HelmRelease reconciliation is suspended until the upgrade from version 1.5.0 to 2.0.0 is applied",
		}, decision)
	})

	notSuspendedTests := []struct {
		name    string
		dogu    *v3beta1.Dogu
		objects []client.Object
	}{
		{name: "upgrade the HelmRelease already requests, while Flux deploys it", dogu: testDogu("2.0.0"), objects: []client.Object{releaseRequesting("1.5.0", "2.0.0")}},
		{name: "deployed upgrade", dogu: testDogu("2.0.0"), objects: []client.Object{releaseRequesting("2.0.0", "2.0.0")}},
		{name: "new installation without HelmRelease", dogu: testDogu("2.0.0")},
		{name: "downgrade", dogu: testDogu("1.0.0"), objects: []client.Object{releaseRequesting("1.5.0", "1.5.0")}},
	}
	for _, tt := range notSuspendedTests {
		t.Run("does not suspend a "+tt.name, func(t *testing.T) {
			decision, err := suspendPredicate(t, tt.objects...).ShouldSuspend(context.Background(), tt.dogu)

			require.NoError(t, err)
			assert.False(t, decision.Suspend)
		})
	}

	t.Run("fails if the version change cannot be detected", func(t *testing.T) {
		scheme := runtime.NewScheme()
		require.NoError(t, fluxhelm.AddToScheme(scheme))
		failing := fake.NewClientBuilder().WithScheme(scheme).WithInterceptorFuncs(interceptor.Funcs{
			Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
				return assert.AnError
			},
		}).Build()

		_, err := NewSuspendPredicate(NewDetector(failing)).ShouldSuspend(context.Background(), testDogu("2.0.0"))

		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to detect version change")
	})
}
