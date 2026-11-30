package install

import (
	"context"
	"testing"

	doguv3 "github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	stepsv3 "github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3"
	flux "github.com/fluxcd/helm-controller/api/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func newSuspendForUpgradeTestDogu() *doguv3.Dogu {
	return &doguv3.Dogu{
		ObjectMeta: metav1.ObjectMeta{Name: "ldap", Namespace: "ecosystem"},
		Spec:       doguv3.DoguSpec{Name: "ldap", Version: "2.0.0"},
	}
}

func preparationReturning(t *testing.T, dogu *doguv3.Dogu, preparing bool, err error) *MockUpgradePreparation {
	t.Helper()
	preparation := NewMockUpgradePreparation(t)
	preparation.EXPECT().PreparingUpgrade(mock.Anything, dogu).Return(preparing, err)
	return preparation
}

// releaseGetter returns a K8sClient that reads the given HelmRelease.
func releaseGetter(t *testing.T, release *flux.HelmRelease) *MockK8sClient {
	t.Helper()
	k8sClient := NewMockK8sClient(t)
	k8sClient.EXPECT().Get(mock.Anything, client.ObjectKey{Namespace: "ecosystem", Name: "ldap"}, mock.AnythingOfType("*v2.HelmRelease")).
		RunAndReturn(func(_ context.Context, _ client.ObjectKey, obj client.Object, _ ...client.GetOption) error {
			release.DeepCopyInto(obj.(*flux.HelmRelease))
			return nil
		})
	return k8sClient
}

func upgradeRelease(suspend bool, generation, observedGeneration int64) *flux.HelmRelease {
	return &flux.HelmRelease{
		ObjectMeta: metav1.ObjectMeta{Name: "ldap", Namespace: "ecosystem", Generation: generation},
		Spec:       flux.HelmReleaseSpec{Suspend: suspend},
		Status:     flux.HelmReleaseStatus{ObservedGeneration: observedGeneration},
	}
}

func TestSuspendForUpgradeStep_Run(t *testing.T) {
	t.Run("does nothing for a paused dogu", func(t *testing.T) {
		dogu := newSuspendForUpgradeTestDogu()
		dogu.Spec.PauseReconciliation = true

		got := NewSuspendForUpgradeStep(NewMockUpgradePreparation(t), NewMockK8sClient(t), NewMockEventRecorder(t)).Run(t.Context(), dogu)

		assert.Equal(t, stepsv3.Continue(), got)
	})

	t.Run("does nothing if no upgrade is prepared", func(t *testing.T) {
		dogu := newSuspendForUpgradeTestDogu()

		got := NewSuspendForUpgradeStep(preparationReturning(t, dogu, false, nil), NewMockK8sClient(t), NewMockEventRecorder(t)).Run(t.Context(), dogu)

		assert.Equal(t, stepsv3.Continue(), got)
	})

	t.Run("suspends the release while preparing and waits for Flux to confirm it", func(t *testing.T) {
		dogu := newSuspendForUpgradeTestDogu()
		k8sClient := releaseGetter(t, upgradeRelease(false, 1, 1))
		k8sClient.EXPECT().Patch(mock.Anything, mock.AnythingOfType("*v2.HelmRelease"), mock.Anything).
			RunAndReturn(func(_ context.Context, obj client.Object, _ client.Patch, _ ...client.PatchOption) error {
				release := obj.(*flux.HelmRelease)
				assert.True(t, release.Spec.Suspend)
				release.Generation = 2
				return nil
			})

		recorder := NewMockEventRecorder(t)
		recorder.EXPECT().Event(dogu, corev1.EventTypeNormal, ReasonUpgradeInProgress, "HelmRelease suspended while the upgrade is prepared")

		got := NewSuspendForUpgradeStep(preparationReturning(t, dogu, true, nil), k8sClient, recorder).Run(t.Context(), dogu)

		assert.Equal(t, stepsv3.RequeueAfter(defaultRequeueAfter, doguv3.ReasonUpgrading, messageWaitingForUpgradeSuspension), got)
	})

	t.Run("waits while Flux has not confirmed the suspended release", func(t *testing.T) {
		dogu := newSuspendForUpgradeTestDogu()

		got := NewSuspendForUpgradeStep(preparationReturning(t, dogu, true, nil), releaseGetter(t, upgradeRelease(true, 2, 1)), NewMockEventRecorder(t)).Run(t.Context(), dogu)

		assert.Equal(t, stepsv3.RequeueAfter(defaultRequeueAfter, doguv3.ReasonUpgrading, messageWaitingForUpgradeSuspension), got)
	})

	t.Run("continues once Flux confirmed the suspended release", func(t *testing.T) {
		dogu := newSuspendForUpgradeTestDogu()

		got := NewSuspendForUpgradeStep(preparationReturning(t, dogu, true, nil), releaseGetter(t, upgradeRelease(true, 2, 2)), NewMockEventRecorder(t)).Run(t.Context(), dogu)

		assert.Equal(t, stepsv3.Continue(), got)
	})

	t.Run("requeues if the upgrade preparation cannot be checked", func(t *testing.T) {
		dogu := newSuspendForUpgradeTestDogu()

		got := NewSuspendForUpgradeStep(preparationReturning(t, dogu, false, assert.AnError), NewMockK8sClient(t), NewMockEventRecorder(t)).Run(t.Context(), dogu)

		require.ErrorIs(t, got.Err, assert.AnError)
		assert.Equal(t, doguv3.ReasonUpgrading, got.ReadyReason)
	})

	t.Run("requeues if the release cannot be read", func(t *testing.T) {
		dogu := newSuspendForUpgradeTestDogu()
		k8sClient := NewMockK8sClient(t)
		k8sClient.EXPECT().Get(mock.Anything, mock.Anything, mock.Anything).Return(assert.AnError)

		got := NewSuspendForUpgradeStep(preparationReturning(t, dogu, true, nil), k8sClient, NewMockEventRecorder(t)).Run(t.Context(), dogu)

		require.ErrorIs(t, got.Err, assert.AnError)
		assert.Equal(t, doguv3.ReasonUpgrading, got.ReadyReason)
	})

	t.Run("requeues if the release cannot be suspended", func(t *testing.T) {
		dogu := newSuspendForUpgradeTestDogu()
		k8sClient := releaseGetter(t, upgradeRelease(false, 1, 1))
		k8sClient.EXPECT().Patch(mock.Anything, mock.Anything, mock.Anything).Return(assert.AnError)

		got := NewSuspendForUpgradeStep(preparationReturning(t, dogu, true, nil), k8sClient, NewMockEventRecorder(t)).Run(t.Context(), dogu)

		require.ErrorIs(t, got.Err, assert.AnError)
		assert.Equal(t, doguv3.ReasonUpgrading, got.ReadyReason)
	})
}
