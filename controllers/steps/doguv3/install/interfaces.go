package install

import (
	"context"

	"github.com/cloudogu/dogu-lib/doguv3"
	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	doguv3steps "github.com/cloudogu/k8s-dogu-operator/v3/controllers/steps/doguv3"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/pvc"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/suspension"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/upgrade"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/values"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/workloads"
	flux "github.com/fluxcd/helm-controller/api/v2"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type DoguRegistryReader interface {
	Get(ctx context.Context, doguIdentifier doguv3.Identifier) (*doguv3.Dogu, error)
}

type chartService interface {
	DoguMetaValues(ctx context.Context, doguResource *v3beta1.Dogu) ([]byte, bool, error)
	RuntimePatchTemplate(ctx context.Context, doguResource *v3beta1.Dogu) ([]byte, bool, error)
	ValidateValues(ctx context.Context, doguResource *v3beta1.Dogu, values map[string]any) error
	Render(ctx context.Context, doguResource *v3beta1.Dogu, values map[string]any) ([]*unstructured.Unstructured, error)
}

type valueAssembler interface {
	Assemble(ctx context.Context, cr *v3beta1.Dogu, valuesMeta, runtimePatchTemplate []byte) (values.Values, error)
}

type ResizeChecker interface {
	Check(ctx context.Context, targetNamespace string, renderedObjects []*unstructured.Unstructured) (pvc.CheckResult, error)
}

type VolumeDiscovery interface {
	Workloads(ctx context.Context, namespace, doguName string) (workloads.Workloads, error)
	Volumes(ctx context.Context, namespace string, workloads workloads.Workloads) ([]pvc.Volume, error)
}

// releaseModifier adjusts the desired HelmRelease of a dogu after its spec has been built.
type releaseModifier interface {
	Modify(ctx context.Context, doguResource *v3beta1.Dogu, release *flux.HelmRelease) error
}

// helmOptionsReader returns the options of the Helm operation that applies an upgrade of a dogu.
type helmOptionsReader interface {
	HelmOptions(ctx context.Context, doguResource *v3beta1.Dogu) (upgrade.HelmOptions, error)
}

// suspendPredicate decides on a reason to suspend the HelmRelease of a dogu, besides a stopped or paused dogu.
type suspendPredicate interface {
	ShouldSuspend(ctx context.Context, doguResource *v3beta1.Dogu) (suspension.Decision, error)
}

type ResizePlanner interface {
	Plan(ctx context.Context, doguResource *v3beta1.Dogu) (pvc.ResizePlan, error)
}

type VolumeGrower interface {
	Grow(ctx context.Context, requests []pvc.ResizeRequest) ([]pvc.GrownClaim, error)
}

type WorkloadRemover interface {
	ReplaceStatefulSets(ctx context.Context, workloads workloads.Workloads, outdatedStatefulSets []types.UID) ([]string, error)
	Unmount(ctx context.Context, namespace string, workloads workloads.Workloads, volumes []pvc.Volume, claims []string) (workloads.UnmountResult, error)
}

type WorkloadScaler interface {
	ScaleDown(ctx context.Context, releaseKey client.ObjectKey, workloads workloads.Workloads) (workloads.ScaleState, error)
}

type UpgradeDetector interface {
	Detect(ctx context.Context, dogu *v3beta1.Dogu) (upgrade.Change, error)
}

type UpgradeScaleSelectors interface {
	ScaleSelectors(ctx context.Context, dogu *v3beta1.Dogu) ([]labels.Selector, error)
}

type K8sClient interface {
	client.Client
}

type EventRecorder interface {
	Event(object runtime.Object, eventtype, reason, message string)
}

type Step interface {
	doguv3steps.Step
}
