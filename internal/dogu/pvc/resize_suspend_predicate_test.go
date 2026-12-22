package pvc

import (
	"errors"
	"testing"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/suspension"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/types"
)

func TestResizeSuspendPredicate_ShouldSuspend(t *testing.T) {
	t.Run("suspends while the resize plan has work", func(t *testing.T) {
		doguResource := newPlannerTestDogu()
		planner := newMockResizePlanner(t)
		planner.EXPECT().Plan(mock.Anything, doguResource).Return(ResizePlan{OutdatedStatefulSets: []types.UID{"sts-uid"}}, nil)

		decision, err := NewResizeSuspendPredicate(planner).ShouldSuspend(t.Context(), doguResource)

		require.NoError(t, err)
		assert.Equal(t, suspension.Decision{
			Suspend: true,
			Reason:  v3beta1.ReasonPVCResizeInProgress,
			Message: "HelmRelease reconciliation is suspended while a PVC resize is in progress",
		}, decision)
	})

	t.Run("does not suspend without resize work", func(t *testing.T) {
		doguResource := newPlannerTestDogu()
		planner := newMockResizePlanner(t)
		planner.EXPECT().Plan(mock.Anything, doguResource).Return(ResizePlan{}, nil)

		decision, err := NewResizeSuspendPredicate(planner).ShouldSuspend(t.Context(), doguResource)

		require.NoError(t, err)
		assert.False(t, decision.Suspend)
	})

	t.Run("fails when the resize plan cannot be derived", func(t *testing.T) {
		doguResource := newPlannerTestDogu()
		planner := newMockResizePlanner(t)
		planner.EXPECT().Plan(mock.Anything, doguResource).Return(ResizePlan{}, errors.New("render failed"))

		_, err := NewResizeSuspendPredicate(planner).ShouldSuspend(t.Context(), doguResource)

		require.ErrorContains(t, err, "failed to check PVC resize requirements: render failed")
	})
}
