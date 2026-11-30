package install

import (
	"context"
	"fmt"

	doguv3 "github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	stepsv3 "github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/logging"
	flux "github.com/fluxcd/helm-controller/api/v2"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const messageWaitingForUpgradeSuspension = "Waiting for Flux to confirm the suspended HelmRelease before the upgrade"

// SuspendForUpgradeStep suspends the HelmRelease of a dogu while its upgrade is prepared.
// It runs before the OCIRepository points to the new chart, because Flux upgrades a resumed release as soon as the chart changes.
// EnsureHelmReleaseStep resumes the release and so starts the rollout by Flux.
type SuspendForUpgradeStep struct {
	preparation   UpgradePreparation
	k8sClient     K8sClient
	eventRecorder EventRecorder
}

// NewSuspendForUpgradeStep creates the step.
func NewSuspendForUpgradeStep(preparation UpgradePreparation, k8sClient K8sClient, recorder EventRecorder) *SuspendForUpgradeStep {
	return &SuspendForUpgradeStep{preparation: preparation, k8sClient: k8sClient, eventRecorder: recorder}
}

func (s *SuspendForUpgradeStep) Run(ctx context.Context, doguResource *doguv3.Dogu) stepsv3.StepResult {
	if doguResource.Spec.PauseReconciliation {
		return stepsv3.Continue()
	}

	preparing, err := s.preparation.PreparingUpgrade(ctx, doguResource)
	if err != nil {
		return stepsv3.RequeueWithError(err, doguv3.ReasonUpgrading)
	}

	if !preparing {
		return stepsv3.Continue()
	}

	release := &flux.HelmRelease{}
	key := client.ObjectKey{Namespace: doguResource.Namespace, Name: doguResource.Spec.Name}
	if err = s.k8sClient.Get(ctx, key, release); err != nil {
		return stepsv3.RequeueWithError(fmt.Errorf("failed to get HelmRelease %s: %w", key, err), doguv3.ReasonUpgrading)
	}

	if !release.Spec.Suspend {
		original := release.DeepCopy()
		release.Spec.Suspend = true
		if err = s.k8sClient.Patch(ctx, release, client.MergeFrom(original)); err != nil {
			return stepsv3.RequeueWithError(fmt.Errorf("failed to suspend HelmRelease %s for the upgrade: %w", key, err), doguv3.ReasonUpgrading)
		}

		s.eventRecorder.Event(doguResource, corev1.EventTypeNormal, ReasonUpgradeInProgress, "HelmRelease suspended while the upgrade is prepared")
		logging.Info(ctx, "Suspended HelmRelease for the upgrade", "name", release.Name)
	}

	// Flux confirms the suspension by observing its generation. Until then, it may still upgrade on a new chart.
	if release.Status.ObservedGeneration != release.Generation {
		return stepsv3.RequeueAfter(defaultRequeueAfter, doguv3.ReasonUpgrading, messageWaitingForUpgradeSuspension)
	}

	return stepsv3.Continue()
}
