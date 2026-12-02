package upgrade

import (
	"context"
	"fmt"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/suspension"
)

// ReasonUpgradeInProgress is the reason for the Suspended condition while an upgrade waits to be applied to the HelmRelease.
//
// TODO: move to k8s-dogu-lib next to the other reasons of the Suspended condition.
const ReasonUpgradeInProgress = "UpgradeInProgress"

// SuspendPredicate suspends the HelmRelease of a dogu while an upgrade is outstanding. The HelmRelease refers to the
// OCIRepository of the dogu, so Flux would otherwise upgrade it with the old values as soon as the OCIRepository serves
// the new chart. EnsureHelmReleaseStep resumes it together with the values and options of the upgrade.
type SuspendPredicate struct {
	detector ChangeDetector
}

func NewSuspendPredicate(detector ChangeDetector) *SuspendPredicate {
	return &SuspendPredicate{detector: detector}
}

// ShouldSuspend suspends only until the HelmRelease requests the target version, so the upgrade Flux deploys afterwards is not interrupted.
func (sp *SuspendPredicate) ShouldSuspend(ctx context.Context, dogu *v3beta1.Dogu) (suspension.Decision, error) {
	change, err := sp.detector.Detect(ctx, dogu)
	if err != nil {
		return suspension.Decision{}, fmt.Errorf("failed to detect version change of dogu %q: %w", dogu.Name, err)
	}

	if change.Kind != Upgrade || change.Requested {
		return suspension.Decision{}, nil
	}

	return suspension.Decision{
		Suspend: true,
		Reason:  ReasonUpgradeInProgress,
		Message: fmt.Sprintf("HelmRelease reconciliation is suspended until the upgrade from version %s to %s is applied", change.Installed, change.Target),
	}, nil
}
