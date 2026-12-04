package install

import (
	"context"
	"errors"
	"fmt"

	doguv3 "github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	stepsv3 "github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3"
	doguupgrade "github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/upgrade"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/workloads"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/logging"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	// ReasonScalingDownForUpgrade is the reason of the event recorded when workloads are scaled down before an upgrade.
	ReasonScalingDownForUpgrade = "ScalingDownForUpgrade"
	// ReasonInvalidUpgradeDescriptor is the reason when the upgrade descriptor cannot be parsed, is ambiguous or has an invalid selector.
	ReasonInvalidUpgradeDescriptor = "InvalidUpgradeDescriptor"
)

const (
	messageWaitingForUpgradeSuspension = "Waiting for Flux to confirm the suspended HelmRelease before the upgrade"
	messageWaitingForUpgradeScaleDown  = "Waiting for the selected workloads to scale down before the upgrade"
)

// ScaleDownForUpgradeStep scales the workloads of a dogu to zero that the upgrade descriptor of the target chart selects,
// so that the pre-upgrade hooks can mount their volumes.
type ScaleDownForUpgradeStep struct {
	detector      UpgradeDetector
	selectors     UpgradeScaleSelectors
	discovery     VolumeDiscovery
	scaler        WorkloadScaler
	eventRecorder EventRecorder
}

// NewScaleDownForUpgradeStep creates the step.
func NewScaleDownForUpgradeStep(detector UpgradeDetector, selectors UpgradeScaleSelectors, discovery VolumeDiscovery, scaler WorkloadScaler, recorder EventRecorder) *ScaleDownForUpgradeStep {
	return &ScaleDownForUpgradeStep{
		detector:      detector,
		selectors:     selectors,
		discovery:     discovery,
		scaler:        scaler,
		eventRecorder: recorder,
	}
}

func (s *ScaleDownForUpgradeStep) Run(ctx context.Context, doguResource *doguv3.Dogu) stepsv3.StepResult {
	if doguResource.Spec.PauseReconciliation {
		return stepsv3.Continue()
	}

	change, err := s.detector.Detect(ctx, doguResource)
	if err != nil {
		return stepsv3.RequeueWithError(err, doguv3.ReasonUpgrading)
	}

	if !change.Preparing() {
		return stepsv3.Continue()
	}

	selectors, err := s.selectors.ScaleSelectors(ctx, doguResource)
	if errors.Is(err, doguupgrade.ErrInvalidDescriptor) {
		return stepsv3.Abort(ReasonInvalidUpgradeDescriptor, err.Error())
	}

	if err != nil {
		return stepsv3.RequeueWithError(err, doguv3.ReasonUpgrading)
	}

	if len(selectors) == 0 {
		return stepsv3.Continue()
	}

	found, err := s.discovery.Workloads(ctx, doguResource.Namespace, doguResource.Spec.Name)
	if err != nil {
		return stepsv3.RequeueWithError(err, doguv3.ReasonUpgrading)
	}

	selected := selectWorkloads(ctx, found, selectors)
	if selected.IsEmpty() {
		return stepsv3.Continue()
	}

	return s.scaleDown(ctx, doguResource, selected)
}

func (s *ScaleDownForUpgradeStep) scaleDown(ctx context.Context, doguResource *doguv3.Dogu, selected workloads.Workloads) stepsv3.StepResult {
	// Counted before scaling, because the scaler sets the replicas to zero.
	running := runningWorkloads(selected)

	state, err := s.scaler.ScaleDown(ctx, client.ObjectKey{Namespace: doguResource.Namespace, Name: doguResource.Spec.Name}, selected)
	if err != nil {
		return stepsv3.RequeueWithError(err, doguv3.ReasonUpgrading)
	}

	switch state {
	case workloads.WaitingForSuspension, workloads.WaitingForRelease:
		return stepsv3.RequeueAfter(defaultRequeueAfter, doguv3.ReasonUpgrading, messageWaitingForUpgradeSuspension)
	case workloads.ScalingDown:
		// Workloads without replicas were scaled down in an earlier pass, so the event is recorded once per upgrade.
		if running > 0 {
			s.eventRecorder.Event(doguResource, corev1.EventTypeNormal, ReasonScalingDownForUpgrade, fmt.Sprintf("Scaling down %d workloads before the upgrade", running))
		}

		return stepsv3.RequeueAfter(defaultRequeueAfter, doguv3.ReasonUpgrading, messageWaitingForUpgradeScaleDown)
	case workloads.ScaledDown:
		return stepsv3.Continue()
	default:
		return stepsv3.RequeueWithError(fmt.Errorf("unknown scale state %d", state), doguv3.ReasonUpgrading)
	}
}

// selectWorkloads returns the Deployments and StatefulSets that match one of the selectors.
// DaemonSets are never scaled, because they have no replicas.
func selectWorkloads(ctx context.Context, found workloads.Workloads, selectors []labels.Selector) workloads.Workloads {
	selected := workloads.Workloads{}
	for _, deployment := range found.Deployments {
		if matchesAnySelector(selectors, deployment.Labels) {
			selected.Deployments = append(selected.Deployments, deployment)
		}
	}

	for _, statefulSet := range found.StatefulSets {
		if matchesAnySelector(selectors, statefulSet.Labels) {
			selected.StatefulSets = append(selected.StatefulSets, statefulSet)
		}
	}

	for _, daemonSet := range found.DaemonSets {
		if matchesAnySelector(selectors, daemonSet.Labels) {
			logging.Info(ctx, "Ignoring selected DaemonSet before the upgrade, because DaemonSets cannot be scaled", "name", daemonSet.Name)
		}
	}

	return selected
}

func matchesAnySelector(selectors []labels.Selector, labelSet map[string]string) bool {
	for _, selector := range selectors {
		if selector.Matches(labels.Set(labelSet)) {
			return true
		}
	}

	return false
}

// runningWorkloads counts the workloads that still request replicas.
func runningWorkloads(selected workloads.Workloads) int {
	running := 0
	for _, deployment := range selected.Deployments {
		if workloads.ReplicasOrDefault(deployment.Spec.Replicas) > 0 {
			running++
		}
	}

	for _, statefulSet := range selected.StatefulSets {
		if workloads.ReplicasOrDefault(statefulSet.Spec.Replicas) > 0 {
			running++
		}
	}

	return running
}
