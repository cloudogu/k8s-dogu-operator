package pvc

import (
	"context"
	"fmt"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// chartRenderer renders the chart of a dogu with its assembled values.
type chartRenderer interface {
	Render(ctx context.Context, doguResource *v3beta1.Dogu) ([]*unstructured.Unstructured, error)
}

// suspendReader reports whether the HelmRelease of a dogu is requested to be suspended.
type suspendReader interface {
	Suspended(ctx context.Context, name, namespace string) (bool, error)
}

// VolumeResizePlanner derives the ResizePlan of a dogu, so that suspending the HelmRelease and requesting the resize act on the same rules.
type VolumeResizePlanner struct {
	renderer      chartRenderer
	resizeChecker ResizeChecker
	// suspension reads the release uncached, so that suspending the release and requesting the resize see the same suspend state.
	suspension       suspendReader
	offlineExpansion bool
}

func NewVolumeResizePlanner(renderer chartRenderer, resizeChecker ResizeChecker, suspension suspendReader, offlineExpansion bool) *VolumeResizePlanner {
	return &VolumeResizePlanner{
		renderer:         renderer,
		resizeChecker:    resizeChecker,
		suspension:       suspension,
		offlineExpansion: offlineExpansion,
	}
}

func (vrp *VolumeResizePlanner) Plan(ctx context.Context, doguResource *v3beta1.Dogu) (ResizePlan, error) {
	rendered, err := vrp.renderer.Render(ctx, doguResource)
	if err != nil {
		return ResizePlan{}, fmt.Errorf("failed to render chart: %w", err)
	}

	checkResult, err := vrp.resizeChecker.Check(ctx, doguResource.Namespace, rendered)
	if err != nil {
		return ResizePlan{}, fmt.Errorf("failed to check volumes for resizing: %w", err)
	}

	// The unmounting phase only matters for claims still growing offline, so skip reading the release otherwise.
	// A suspended release means an earlier pass of an offline resize stopped before EnsureHelmReleaseStep, which resumes it;
	// the claims grown in that pass must stay unmounted until then.
	inUnmountingPhase := false
	if vrp.offlineExpansion && len(checkResult.InProgress) > 0 {
		inUnmountingPhase, err = vrp.suspension.Suspended(ctx, doguResource.Spec.Name, doguResource.Namespace)
		if err != nil {
			return ResizePlan{}, fmt.Errorf("failed to determine whether the HelmRelease is suspended: %w", err)
		}
	}

	return NewResizePlan(checkResult, inUnmountingPhase, vrp.offlineExpansion), nil
}
