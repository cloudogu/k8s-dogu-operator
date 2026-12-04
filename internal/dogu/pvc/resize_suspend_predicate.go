package pvc

import (
	"context"
	"fmt"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/suspension"
)

const messagePVCResizeInProgress = "HelmRelease reconciliation is suspended while a PVC resize is in progress"

type resizePlanner interface {
	Plan(ctx context.Context, doguResource *v3beta1.Dogu) (ResizePlan, error)
}

// ResizeSuspendPredicate suspends the HelmRelease of a dogu until its volume resize is carried out,
// so that Helm neither reverts the grown claims nor remounts the claims growing offline.
type ResizeSuspendPredicate struct {
	planner resizePlanner
}

func NewResizeSuspendPredicate(planner resizePlanner) *ResizeSuspendPredicate {
	return &ResizeSuspendPredicate{planner: planner}
}

func (rsp *ResizeSuspendPredicate) ShouldSuspend(ctx context.Context, doguResource *v3beta1.Dogu) (suspension.Decision, error) {
	plan, err := rsp.planner.Plan(ctx, doguResource)
	if err != nil {
		return suspension.Decision{}, fmt.Errorf("failed to check PVC resize requirements: %w", err)
	}
	if !plan.HasWork() {
		return suspension.Decision{}, nil
	}

	return suspension.Decision{
		Suspend: true,
		Reason:  v3beta1.ReasonPVCResizeInProgress,
		Message: messagePVCResizeInProgress,
	}, nil
}
