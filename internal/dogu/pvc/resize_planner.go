package pvc

import (
	"context"
	"fmt"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	flux "github.com/fluxcd/helm-controller/api/v2"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// chartRenderer renders the chart of a dogu with its assembled values.
type chartRenderer interface {
	Render(ctx context.Context, doguResource *v3beta1.Dogu) ([]*unstructured.Unstructured, error)
}

// VolumeResizePlanner derives the ResizePlan of a dogu, so that suspending the HelmRelease and requesting the resize act on the same rules.
type VolumeResizePlanner struct {
	renderer      chartRenderer
	resizeChecker ResizeChecker
	// apiReader reads the release uncached, so that both steps see the same suspend state.
	apiReader        client.Reader
	offlineExpansion bool
}

func NewVolumeResizePlanner(renderer chartRenderer, resizeChecker ResizeChecker, apiReader client.Reader, offlineExpansion bool) *VolumeResizePlanner {
	return &VolumeResizePlanner{
		renderer:         renderer,
		resizeChecker:    resizeChecker,
		apiReader:        apiReader,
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

	// the suspend state only matters for claims still growing offline, so skip reading the release otherwise
	inUnmountingPhase := false
	if vrp.offlineExpansion && len(checkResult.InProgress) > 0 {
		inUnmountingPhase, err = vrp.releaseSuspended(ctx, doguResource)
		if err != nil {
			return ResizePlan{}, err
		}
	}

	return NewResizePlan(checkResult, inUnmountingPhase, vrp.offlineExpansion), nil
}

// releaseSuspended A suspended release means an earlier pass of an offline resize stopped before EnsureHelmReleaseStep,
// which resumes it; the claims grown in that pass must stay unmounted until then.
func (vrp *VolumeResizePlanner) releaseSuspended(ctx context.Context, doguResource *v3beta1.Dogu) (bool, error) {
	release := &flux.HelmRelease{}
	err := vrp.apiReader.Get(ctx, client.ObjectKey{Namespace: doguResource.Namespace, Name: doguResource.Spec.Name}, release)
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("failed to get HelmRelease %q: %w", doguResource.Spec.Name, err)
	}

	return release.Spec.Suspend, nil
}
