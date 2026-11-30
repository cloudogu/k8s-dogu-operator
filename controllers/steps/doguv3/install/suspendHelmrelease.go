package install

import (
	"context"
	"fmt"

	doguv3 "github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	stepsv3 "github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/logging"
	flux "github.com/fluxcd/helm-controller/api/v2"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	messageNotSuspended         = "HelmRelease reconciliation is enabled"
	messageDoguStopped          = "HelmRelease reconciliation is suspended because the Dogu is stopped"
	messageReconciliationPaused = "HelmRelease reconciliation is suspended because spec.pauseReconciliation is set"
)

// SuspendHelmReleaseStep ensures the HelmRelease is suspended under certain conditions.
// A stopped or paused dogu always suspends the HelmRelease; further reasons are configured as predicates.
type SuspendHelmReleaseStep struct {
	k8sClient     K8sClient
	eventRecorder EventRecorder
	predicates    []suspendPredicate
	// conditionOnSuspendOnly leaves the Suspended condition untouched unless the step suspends the HelmRelease.
	conditionOnSuspendOnly bool
}

// SuspendHelmReleaseOption configures a SuspendHelmReleaseStep.
type SuspendHelmReleaseOption func(*SuspendHelmReleaseStep)

// WithSuspendPredicates adds reasons to suspend the HelmRelease. They are asked in the given order after
// the stopped and paused checks, and the first one deciding to suspend determines the reason.
func WithSuspendPredicates(predicates ...suspendPredicate) SuspendHelmReleaseOption {
	return func(step *SuspendHelmReleaseStep) {
		step.predicates = append(step.predicates, predicates...)
	}
}

// WithConditionOnSuspendOnly lets the step write the Suspended condition only when it suspends the HelmRelease.
// Without a reason to suspend, it leaves the condition to a later instance of the step that knows all reasons,
// so two instances in one use-case do not overwrite each other's condition on every reconcile.
func WithConditionOnSuspendOnly() SuspendHelmReleaseOption {
	return func(step *SuspendHelmReleaseStep) {
		step.conditionOnSuspendOnly = true
	}
}

func NewSuspendHelmReleaseStep(k8sClient K8sClient, recorder EventRecorder, opts ...SuspendHelmReleaseOption) *SuspendHelmReleaseStep {
	step := &SuspendHelmReleaseStep{
		k8sClient:     k8sClient,
		eventRecorder: recorder,
	}

	for _, opt := range opts {
		opt(step)
	}

	return step
}

type desiredState struct {
	suspendHelmRelease bool
	reason             string
	message            string
}

func (shr *SuspendHelmReleaseStep) Run(ctx context.Context, doguResource *doguv3.Dogu) stepsv3.StepResult {
	// get Helm release if it exists
	helmRelease, err := shr.existingHelmRelease(ctx, doguResource)
	if err != nil {
		return stepsv3.RequeueWithError(err, doguv3.ReasonInstalling)
	}
	if helmRelease == nil {
		// if there is no helm release to suspend, continue to the next step
		return stepsv3.Continue()
	}

	targetState, err := shr.expectedState(ctx, doguResource)
	if err != nil {
		return stepsv3.RequeueWithError(err, doguv3.ReasonInstalling)
	}

	return shr.suspendOrRelease(ctx, doguResource, helmRelease, targetState)
}

func (shr *SuspendHelmReleaseStep) suspendOrRelease(ctx context.Context, doguResource *doguv3.Dogu, helmRelease *flux.HelmRelease, targetState desiredState) stepsv3.StepResult {
	if shr.conditionOnSuspendOnly && !targetState.suspendHelmRelease {
		return stepsv3.Continue()
	}

	err := shr.setSuspendValueOfHelmRelease(ctx, helmRelease, targetState.suspendHelmRelease)
	if err != nil {
		return stepsv3.RequeueWithError(err, doguv3.ReasonReconciliationPaused)
	}

	var result = stepsv3.Continue()
	if err := shr.setSuspendedConditionOnDoguCR(ctx, doguResource, targetState); err != nil {
		result = stepsv3.RequeueWithError(err, doguv3.ReasonReconciliationPaused)
	}
	return result
}

func (shr *SuspendHelmReleaseStep) existingHelmRelease(ctx context.Context, doguResource *doguv3.Dogu) (*flux.HelmRelease, error) {
	release := &flux.HelmRelease{}
	err := shr.k8sClient.Get(ctx, client.ObjectKey{Namespace: doguResource.Namespace, Name: doguResource.Spec.Name}, release)
	if apierrors.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return release, fmt.Errorf("failed to get HelmRelease %q before suspending: %w", doguResource.Spec.Name, err)
	}
	return release, nil
}

func (shr *SuspendHelmReleaseStep) expectedState(ctx context.Context, doguResource *doguv3.Dogu) (desiredState, error) {
	if doguResource.Spec.PauseReconciliation {
		return desiredState{
			suspendHelmRelease: true,
			reason:             doguv3.ReasonReconciliationPaused,
			message:            messageReconciliationPaused,
		}, nil
	}
	if doguResource.Spec.Stopped {
		return desiredState{
			suspendHelmRelease: true,
			reason:             doguv3.ReasonDoguStopped,
			message:            messageDoguStopped,
		}, nil
	}

	for _, predicate := range shr.predicates {
		decision, err := predicate.ShouldSuspend(ctx, doguResource)
		if err != nil {
			return desiredState{}, fmt.Errorf("failed to decide on suspending HelmRelease: %w", err)
		}

		if decision.Suspend {
			return desiredState{
				suspendHelmRelease: true,
				reason:             decision.Reason,
				message:            decision.Message,
			}, nil
		}
	}

	return desiredState{
		suspendHelmRelease: false,
		reason:             doguv3.ReasonNotSuspended,
		message:            messageNotSuspended,
	}, nil
}

func (shr *SuspendHelmReleaseStep) setSuspendValueOfHelmRelease(ctx context.Context, release *flux.HelmRelease, suspend bool) (err error) {
	if release.Spec.Suspend == suspend {
		return nil
	}
	// only write to release now if suspend == true, as the unsuspend gets handled automatically later by helmRelease step
	if !suspend {
		logging.Info(ctx, "Suspension on HelmRelease for dogu will be released", "name", release.Name)
		return nil
	}
	releaseCR := release.DeepCopy()
	releaseCR.Spec.Suspend = suspend
	if err := shr.k8sClient.Patch(ctx, releaseCR, client.MergeFrom(release)); err != nil {
		return fmt.Errorf("failed to suspend HelmRelease %q: %w", release.Name, err)
	}
	logging.Info(ctx, "Suspended HelmRelease for dogu", "name", release.Name)
	return nil
}

func (shr *SuspendHelmReleaseStep) setSuspendedConditionOnDoguCR(ctx context.Context, doguResource *doguv3.Dogu, targetState desiredState) error {
	status := metav1.ConditionFalse
	if targetState.suspendHelmRelease {
		status = metav1.ConditionTrue
	}
	condition := metav1.Condition{
		Type:               doguv3.ConditionSuspended,
		Status:             status,
		Reason:             targetState.reason,
		Message:            targetState.message,
		ObservedGeneration: doguResource.Generation,
	}
	if !apimeta.SetStatusCondition(&doguResource.Status.Conditions, condition) {
		return nil
	}

	if err := shr.k8sClient.Status().Update(ctx, doguResource); err != nil {
		return fmt.Errorf("failed to update Dogu suspended condition: %w", err)
	}
	return nil
}
