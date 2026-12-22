package doguv3

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	v3 "github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3"
	"github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3/deletion"
	"github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3/install"
	"github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3/migration"
	"github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3/upgrade"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/logging"
	coreV1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	ReasonReconcileSuccess = "ReconcileSucceeded"
)

// DoguUseCase is a controlling structure responsible for handling all those actions that occur within the dogu's lifecycle phase.
// The actions are set up as [v3.Step]s during the use-case construction, independently of the dogu at hand, i. e. different
// dogus within the same lifecycle phase traverse the same list of steps.
type DoguUseCase struct {
	steps         []Step
	k8sClient     K8sClient
	eventRecorder EventRecorder
}

func NewDoguDeleteUseCase(
	unsuspendStep *deletion.UnsuspendHelmReleaseStep,
	deleteHelmReleaseStep *deletion.DeleteHelmReleaseStep,
	deleteOCIRepositoryStep *deletion.DeleteOCIRepositoryStep,
	removeFinalizerStep *deletion.RemoveFinalizerStep,
	client K8sClient, recorder EventRecorder) *DoguUseCase {
	return &DoguUseCase{
		steps: []Step{
			// Unsuspend first so a suspended HelmRelease is actually processed (and thus uninstalled)
			// by flux once we delete it. Then delete the HelmRelease and wait for flux to finish the
			// uninstall, delete the chart source, and finally drop the finalizer so the dogu cr is removed.
			unsuspendStep,
			deleteHelmReleaseStep,
			deleteOCIRepositoryStep,
			removeFinalizerStep,
		},
		k8sClient:     client,
		eventRecorder: recorder,
	}
}

// NewDoguInstallOrChangeUseCase creates a new DoguUseCase instance with the given steps.
// The steps are executed in the order they are provided.
// With new steps the parameter list will grow.
// Unfortunately, this is the only way to provide the steps in the correct order.
// Uber fx provides value groups to use variadic parameters like NewDoguInstallOrChangeUseCase(steps ...doguv3.Step),
// but these are unordered.
func NewDoguInstallOrChangeUseCase(
	finalizerStep *install.CreateFinalizerStep,
	validateUpgradeStep *upgrade.ValidateUpgradeStep,
	upgradeSuspendStep *install.SuspendHelmReleaseStep,
	ociStep *install.EnsureOCIRepositoryStep,
	waitOCIStep *install.WaitForOCIRepositoryReadyStep,
	validateChartStep *install.ValidateChartStep,
	suspendHelmReleaseStep *install.SuspendHelmReleaseStep,
	scaleDownForUpgradeStep *install.ScaleDownForUpgradeStep,
	requestVolumeResizeStep *install.RequestVolumeResizeStep,
	helmReleaseStep *install.EnsureHelmReleaseStep,
	helmReleaseStatusStep *install.HelmReleaseStatusStep,
	updatePendingStep *install.UpdatePendingStep,
	exportModeStep *install.ExportModeStep,
	volumeStatusStep *install.VolumeStatusStep,
	descriptorStep *install.DescriptorStep,
	client K8sClient, recorder EventRecorder) *DoguUseCase {
	return &DoguUseCase{
		steps: []Step{
			// Execute the current export mode step first because it only creates a condition with "not implemented" reason.
			// If the functionality of the export mode for dogu v3 will be developed the position may change in the execution order.
			exportModeStep,
			// CreateFinalizerStep MUST run before any owned resource (OCIRepository, HelmRelease) is
			// created, so a delete racing an install can never orphan those resources. (In v2 the
			// finalizer is added after its read-only gate steps, but likewise before resource creation;
			// v3 has no such gate steps, so "first" is the equivalent placement.)
			finalizerStep,
			// A version change is validated against the dogu registry before the OCIRepository is switched to the new chart,
			// so a refused upgrade leaves the chart source and thus the release of the dogu untouched.
			validateUpgradeStep,
			// The HelmRelease refers to the OCIRepository, so it is suspended for an outstanding upgrade before the
			// OCIRepository serves the new chart; otherwise Flux would upgrade it with the old values right away.
			upgradeSuspendStep,
			ociStep,
			waitOCIStep,
			validateChartStep,
			suspendHelmReleaseStep,
			install.NewStopWorkloadsStep(client),
			scaleDownForUpgradeStep,
			requestVolumeResizeStep,
			helmReleaseStep,
			helmReleaseStatusStep,
			updatePendingStep,
			volumeStatusStep,
			// The descriptor reflects the chart the OCIRepository serves. Running last covers installation, upgrade and
			// migration (which requeues into this chain) and does not delay the steps that bring the dogu up.
			descriptorStep,
		},
		k8sClient:     client,
		eventRecorder: recorder,
	}
}

// NewDoguMigrationUseCase creates a new DoguUseCase instance that migrates a v2 dogu to v3.
// The steps are executed in the order they are provided.
func NewDoguMigrationUseCase(
	finalizerStep *install.CreateFinalizerStep,
	migrationPreconditionsStep *migration.MigrationPreconditionsStep,
	ociStep *install.EnsureOCIRepositoryStep,
	waitOCIStep *install.WaitForOCIRepositoryReadyStep,
	validateChartStep *install.ValidateChartStep,
	migrationVersionStep *migration.MigrationVersionStep,
	migrationSecretStep *migration.MigrationSecretStep,
	migrateDoguPVCStep *migration.MigrateDoguPVCStep,
	cleanupV2ResourcesStep *migration.CleanupV2ResourcesStep,
	prepareMigrationJobsStep *migration.PrepareMigrationJobsStep,
	migrationHelmReleaseStep *install.EnsureHelmReleaseStep,
	migrationJobStep *migration.MigrationJobStep,
	migrationCleanupStep *migration.MigrationCleanupStep,
	client K8sClient,
	recorder EventRecorder,
) *DoguUseCase {
	return &DoguUseCase{
		steps: []Step{
			finalizerStep,
			migrationPreconditionsStep,
			// The chart is validated before the migration, so that a v2 dogu is never removed for a chart that cannot be installed.
			ociStep,
			waitOCIStep,
			validateChartStep,
			// The version is checked against the chart, so it needs the chart that the steps above provide.
			migrationVersionStep,
			migrationSecretStep,
			migrateDoguPVCStep,
			cleanupV2ResourcesStep,
			prepareMigrationJobsStep,
			migrationHelmReleaseStep,
			migrationJobStep,
			migrationCleanupStep,
		},
		k8sClient:     client,
		eventRecorder: recorder,
	}
}

// HandleUntilApplied acts as the core control function which runs all use-case steps, independently of the dogu at hand. This function will wait until the Step was fully executed, resulting in either
//   - continuing to the next step (if any),
//   - a requeue if a step needs more time or errored in a way that might be handled programmatically
//   - an abortion of the dogus reconciliation
//
// If the dogu executed all steps successfully, the duration and the error will contain null values indicating the dogu phase is done.
func (duc *DoguUseCase) HandleUntilApplied(ctx context.Context, doguResource *v3beta1.Dogu) (time.Duration, error) {
	for _, s := range duc.steps {
		// Name the logger after the step type so every log line carries the step that produced it
		// (e.g. "logger":"DeleteHelmReleaseStep"), without each step having to name itself.
		stepCtx := logging.IntoContext(ctx, logging.FromContext(ctx).WithName(stepName(s)))
		result := s.Run(stepCtx, doguResource)

		// Abort, requeue or error
		if !result.Continue {
			logging.Debug(stepCtx, "Stopping step execution and requeue", "dogu", doguResource.Name)
			return duc.stopStepExecution(ctx, doguResource, result)
		}
	}

	// During deletion the final step removes the finalizer, after which the dogu cr is gone. There is
	// no Ready condition to set (the resource is disappearing) and a Status().Update would race the
	// object's removal and fail with NotFound. So once all deletion steps completed, we are simply done.
	if !doguResource.GetDeletionTimestamp().IsZero() {
		return 0, nil
	}

	// Paused steps may continue after read-only checks; that does not confirm a start.
	if doguResource.Spec.PauseReconciliation {
		return duc.stopStepExecution(ctx, doguResource, v3.Abort(v3beta1.ReasonReconciliationPaused, "Dogu reconciliation is paused"))
	}
	// A completed start also clears progress from a cancelled stop.
	stoppedCondition := meta.FindStatusCondition(doguResource.Status.Conditions, v3beta1.ConditionStopped)
	if !doguResource.Spec.Stopped && (doguResource.Status.Stopped || stoppedCondition != nil) {
		stoppedChanged := doguResource.Status.Stopped
		doguResource.Status.Stopped = false
		conditionChanged := meta.SetStatusCondition(&doguResource.Status.Conditions, metav1.Condition{
			Type: v3beta1.ConditionStopped, Status: metav1.ConditionFalse,
			Reason: v3beta1.ReasonNotStopped, Message: "Dogu workloads are running", ObservedGeneration: doguResource.Generation,
		})
		if stoppedChanged || conditionChanged {
			if err := duc.k8sClient.Status().Update(ctx, doguResource); err != nil {
				if apierrors.IsConflict(err) {
					return 5 * time.Second, nil
				}
				return 0, fmt.Errorf("failed to clear dogu stop status: %w", err)
			}
		}
	}

	// success
	successMessage := "Dogu reconciliation completed successfully"
	if doguResource.Spec.Stopped {
		successMessage = "Dogu workloads are stopped; the desired HelmRelease is prepared"
	}
	err := duc.updateReadyCondition(ctx, doguResource, metav1.ConditionTrue, v3beta1.ReasonSucceeded, successMessage)
	if err != nil {
		if apierrors.IsConflict(err) {
			return 5 * time.Second, nil
		}
		return 0, err
	}
	duc.eventRecorder.Event(doguResource, coreV1.EventTypeNormal, ReasonReconcileSuccess, successMessage)
	logging.Info(ctx, successMessage)

	return 0, nil
}

// stepName derives a human-readable logger name from a step's concrete type (e.g. "DeleteHelmReleaseStep").
// The pointer guard keeps a value-type step from panicking on Elem().
func stepName(s Step) string {
	t := reflect.TypeOf(s)
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.Name()
}

func (duc *DoguUseCase) stopStepExecution(ctx context.Context, doguResource *v3beta1.Dogu, result v3.StepResult) (time.Duration, error) {
	reason, msg := deriveReasonAndMessage(result)
	if err := duc.updateReadyCondition(ctx, doguResource, metav1.ConditionFalse, reason, msg); err != nil {
		if apierrors.IsConflict(err) {
			logging.Debug(ctx, "requeueing due to conflict", "dogu", doguResource.Name)
			return 5 * time.Second, nil
		}

		return result.RequeueAfter, errors.Join(result.Err, err)
	}
	// Only send events on abort and do not send events on requeues because this would flood the apiserver.
	if result.Err == nil && result.RequeueAfter == 0 && reason != v3beta1.ReasonReconciliationPaused {
		logging.Error(ctx, errors.New(result.ReadyMessage), "dogu reconciliation aborted")
		duc.eventRecorder.Event(doguResource, coreV1.EventTypeWarning, result.ReadyReason, result.ReadyMessage)
	}

	if result.Err != nil {
		logging.Error(ctx, result.Err, "dogu reconciliation failed")
	} else {
		logging.Debug(ctx, "requeueing dogu reconciliation", "reason", reason, "requeueAfter", result.RequeueAfter)
	}

	return result.RequeueAfter, result.Err
}

// updateReadyCondition kapselt rein das Aktualisieren der K8s-Ressource
func (duc *DoguUseCase) updateReadyCondition(ctx context.Context, doguResource *v3beta1.Dogu, status metav1.ConditionStatus, reason, message string) error {
	condition := metav1.Condition{
		Type:               v3beta1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: doguResource.Generation,
	}

	if meta.SetStatusCondition(&doguResource.Status.Conditions, condition) {
		if err := duc.k8sClient.Status().Update(ctx, doguResource); err != nil {
			return fmt.Errorf("failed to update dogu status resource: %w", err)
		}
	}

	return nil
}

func deriveReasonAndMessage(result v3.StepResult) (string, string) {
	reason := result.ReadyReason
	msg := result.ReadyMessage

	if reason == "" {
		if result.Err != nil {
			reason = "StepFailed"
		} else if result.RequeueAfter != 0 {
			reason = v3beta1.ReasonInstalling
		} else {
			reason = "ReconciliationAborted"
		}
	}

	if msg == "" {
		if result.Err != nil {
			msg = result.Err.Error()
		} else if result.RequeueAfter != 0 {
			msg = "Waiting for background operation to complete"
		}
	}

	return reason, msg
}
