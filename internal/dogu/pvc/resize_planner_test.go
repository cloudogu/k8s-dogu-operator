package pvc

import (
	"errors"
	"testing"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const testDoguName = "nexus"

func newPlannerTestDogu() *v3beta1.Dogu {
	return &v3beta1.Dogu{Name: testDoguName, Namespace: testNamespace, Spec: v3beta1.DoguSpec{Name: testDoguName}}
}

// suspensionAsked expects the suspension of the release to be asked once and answers it.
func suspensionAsked(t *testing.T, suspended bool, err error) *mockSuspendReader {
	t.Helper()
	reader := newMockSuspendReader(t)
	reader.EXPECT().Suspended(mock.Anything, testDoguName, testNamespace).Return(suspended, err)
	return reader
}

func planFor(t *testing.T, checkResult CheckResult, suspension suspendReader, offlineExpansion bool) (ResizePlan, error) {
	t.Helper()
	doguResource := newPlannerTestDogu()
	renderer := newMockChartRenderer(t)
	renderer.EXPECT().Render(mock.Anything, doguResource).Return(nil, nil)
	checker := NewMockResizeChecker(t)
	checker.EXPECT().Check(mock.Anything, testNamespace, mock.Anything).Return(checkResult, nil)

	return NewVolumeResizePlanner(renderer, checker, suspension, offlineExpansion).Plan(t.Context(), doguResource)
}

func TestVolumeResizePlanner_Plan(t *testing.T) {
	growing := CheckResult{
		ResizeRequests: []ResizeRequest{{PVC: client.ObjectKey{Namespace: testNamespace, Name: "data"}}},
		InProgress:     []client.ObjectKey{{Namespace: testNamespace, Name: "logs"}},
	}

	// The suspend flag does not tell its reason: a release suspended for a stop, a pause or an upgrade keeps the claims
	// still growing offline unmounted as well, until EnsureHelmReleaseStep resumes it.
	t.Run("unmounts the growing claims too while the release is suspended, whatever the reason", func(t *testing.T) {
		plan, err := planFor(t, growing, suspensionAsked(t, true, nil), true)

		require.NoError(t, err)
		assert.Equal(t, growing.ResizeRequests, plan.Grow)
		assert.Equal(t, []string{"data", "logs"}, plan.Unmount)
		assert.True(t, plan.HasWork())
	})

	t.Run("leaves the growing claims mounted once the release is resumed", func(t *testing.T) {
		plan, err := planFor(t, growing, suspensionAsked(t, false, nil), true)

		require.NoError(t, err)
		assert.Equal(t, []string{"data"}, plan.Unmount)
	})

	t.Run("leaves the growing claims mounted while the release is not suspended", func(t *testing.T) {
		plan, err := planFor(t, CheckResult{InProgress: growing.InProgress}, suspensionAsked(t, false, nil), true)

		require.NoError(t, err)
		assert.Empty(t, plan.Unmount)
		assert.False(t, plan.HasWork())
	})

	t.Run("requires suspension for an outdated StatefulSet alone", func(t *testing.T) {
		plan, err := planFor(t, CheckResult{OutdatedStatefulSets: []types.UID{"sts-uid"}}, newMockSuspendReader(t), true)

		require.NoError(t, err)
		assert.True(t, plan.HasWork())
	})

	t.Run("unmounts nothing and ignores the suspension with online expansion", func(t *testing.T) {
		plan, err := planFor(t, growing, newMockSuspendReader(t), false)

		require.NoError(t, err)
		assert.Equal(t, growing.ResizeRequests, plan.Grow)
		assert.Empty(t, plan.Unmount)
	})

	t.Run("fails when the suspension of the release cannot be determined", func(t *testing.T) {
		_, err := planFor(t, growing, suspensionAsked(t, false, errors.New("get failed")), true)

		require.ErrorContains(t, err, "failed to determine whether the HelmRelease is suspended: get failed")
	})

	t.Run("fails when the chart cannot be rendered", func(t *testing.T) {
		doguResource := newPlannerTestDogu()
		renderer := newMockChartRenderer(t)
		renderer.EXPECT().Render(mock.Anything, doguResource).Return(nil, errors.New("render failed"))

		_, err := NewVolumeResizePlanner(renderer, NewMockResizeChecker(t), newMockSuspendReader(t), true).Plan(t.Context(), doguResource)

		require.ErrorContains(t, err, "failed to render chart")
	})

	t.Run("fails when the volumes cannot be checked", func(t *testing.T) {
		doguResource := newPlannerTestDogu()
		renderer := newMockChartRenderer(t)
		renderer.EXPECT().Render(mock.Anything, doguResource).Return(nil, nil)
		checker := NewMockResizeChecker(t)
		checker.EXPECT().Check(mock.Anything, testNamespace, mock.Anything).Return(CheckResult{}, errors.New("check failed"))

		_, err := NewVolumeResizePlanner(renderer, checker, newMockSuspendReader(t), true).Plan(t.Context(), doguResource)

		require.ErrorContains(t, err, "failed to check volumes for resizing")
	})
}
