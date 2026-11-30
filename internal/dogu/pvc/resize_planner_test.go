package pvc

import (
	"context"
	"errors"
	"testing"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	flux "github.com/fluxcd/helm-controller/api/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

const testDoguName = "nexus"

var plannerScheme = func() *runtime.Scheme {
	scheme := runtime.NewScheme()
	_ = flux.AddToScheme(scheme)
	return scheme
}()

func newPlannerTestDogu() *v3beta1.Dogu {
	return &v3beta1.Dogu{Name: testDoguName, Namespace: testNamespace, Spec: v3beta1.DoguSpec{Name: testDoguName}}
}

func plannerTestRelease(suspended bool) *flux.HelmRelease {
	return &flux.HelmRelease{Name: testDoguName, Namespace: testNamespace, Spec: flux.HelmReleaseSpec{Suspend: suspended}}
}

func planFor(t *testing.T, checkResult CheckResult, apiReader client.Reader, offlineExpansion bool) (ResizePlan, error) {
	t.Helper()
	doguResource := newPlannerTestDogu()
	renderer := newMockChartRenderer(t)
	renderer.EXPECT().Render(mock.Anything, doguResource).Return(nil, nil)
	checker := NewMockResizeChecker(t)
	checker.EXPECT().Check(mock.Anything, testNamespace, mock.Anything).Return(checkResult, nil)

	return NewVolumeResizePlanner(renderer, checker, apiReader, offlineExpansion).Plan(t.Context(), doguResource)
}

func TestVolumeResizePlanner_Plan(t *testing.T) {
	growing := CheckResult{
		ResizeRequests: []ResizeRequest{{PVC: client.ObjectKey{Namespace: testNamespace, Name: "data"}}},
		InProgress:     []client.ObjectKey{{Namespace: testNamespace, Name: "logs"}},
	}

	t.Run("unmounts the growing claims too while the release is suspended for the unmounting phase", func(t *testing.T) {
		plan, err := planFor(t, growing, fake.NewClientBuilder().WithScheme(plannerScheme).WithObjects(plannerTestRelease(true)).Build(), true)

		require.NoError(t, err)
		assert.Equal(t, growing.ResizeRequests, plan.Grow)
		assert.Equal(t, []string{"data", "logs"}, plan.Unmount)
		assert.True(t, plan.HasWork())
	})

	t.Run("leaves the growing claims mounted once the release is resumed", func(t *testing.T) {
		plan, err := planFor(t, growing, fake.NewClientBuilder().WithScheme(plannerScheme).WithObjects(plannerTestRelease(false)).Build(), true)

		require.NoError(t, err)
		assert.Equal(t, []string{"data"}, plan.Unmount)
	})

	t.Run("leaves the growing claims mounted without a release", func(t *testing.T) {
		plan, err := planFor(t, CheckResult{InProgress: growing.InProgress}, fake.NewClientBuilder().WithScheme(plannerScheme).Build(), true)

		require.NoError(t, err)
		assert.Empty(t, plan.Unmount)
		assert.False(t, plan.HasWork())
	})

	t.Run("requires suspension for an outdated StatefulSet alone", func(t *testing.T) {
		plan, err := planFor(t, CheckResult{OutdatedStatefulSets: []types.UID{"sts-uid"}}, nil, true)

		require.NoError(t, err)
		assert.True(t, plan.HasWork())
	})

	t.Run("unmounts nothing and ignores the release with online expansion", func(t *testing.T) {
		plan, err := planFor(t, growing, nil, false)

		require.NoError(t, err)
		assert.Equal(t, growing.ResizeRequests, plan.Grow)
		assert.Empty(t, plan.Unmount)
	})

	t.Run("fails when the release cannot be read", func(t *testing.T) {
		failing := fake.NewClientBuilder().WithScheme(plannerScheme).WithInterceptorFuncs(interceptor.Funcs{
			Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
				return errors.New("get failed")
			},
		}).Build()

		_, err := planFor(t, growing, failing, true)

		require.ErrorContains(t, err, "failed to get HelmRelease")
	})

	t.Run("fails when the chart cannot be rendered", func(t *testing.T) {
		doguResource := newPlannerTestDogu()
		renderer := newMockChartRenderer(t)
		renderer.EXPECT().Render(mock.Anything, doguResource).Return(nil, errors.New("render failed"))

		_, err := NewVolumeResizePlanner(renderer, NewMockResizeChecker(t), nil, true).Plan(t.Context(), doguResource)

		require.ErrorContains(t, err, "failed to render chart")
	})

	t.Run("fails when the volumes cannot be checked", func(t *testing.T) {
		doguResource := newPlannerTestDogu()
		renderer := newMockChartRenderer(t)
		renderer.EXPECT().Render(mock.Anything, doguResource).Return(nil, nil)
		checker := NewMockResizeChecker(t)
		checker.EXPECT().Check(mock.Anything, testNamespace, mock.Anything).Return(CheckResult{}, errors.New("check failed"))

		_, err := NewVolumeResizePlanner(renderer, checker, nil, true).Plan(t.Context(), doguResource)

		require.ErrorContains(t, err, "failed to check volumes for resizing")
	})
}
