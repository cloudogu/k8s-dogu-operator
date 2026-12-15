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
	flux2 "github.com/cloudogu/k8s-dogu-operator/v3/internal/flux"
	flux "github.com/fluxcd/helm-controller/api/v2"
	sdk "helm.sh/helm/v4/pkg/release/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type DoguRegistryReader interface {
	Get(ctx context.Context, doguIdentifier doguv3.Identifier) (*doguv3.Descriptor, error)
}

type chartService interface {
	ValidateValues(ctx context.Context, doguResource *v3beta1.Dogu, values map[string]any) error
	Render(ctx context.Context, doguResource *v3beta1.Dogu, values map[string]any) ([]*unstructured.Unstructured, error)
}

// descriptorSource derives the descriptor of the dogu version whose chart is currently in use.
type descriptorSource interface {
	Descriptor(ctx context.Context, doguResource *v3beta1.Dogu) (*doguv3.Descriptor, error)
}

// valuesResolver determines the values a dogu gets.
type valuesResolver interface {
	Resolve(ctx context.Context, dogu *v3beta1.Dogu) (values.Values, error)
}

// doguRenderer renders the chart of a dogu with the values the dogu gets.
type doguRenderer interface {
	Render(ctx context.Context, dogu *v3beta1.Dogu) ([]*unstructured.Unstructured, error)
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

type releaseReader interface {
	StoredRelease(hr *flux.HelmRelease) (*sdk.Release, error)
	ResolveOperation(ctx context.Context, name, namespace string) (flux2.ReleaseOperation, error)
	Suspended(ctx context.Context, name, namespace string) (bool, error)
}

type K8sClient interface {
	client.Client
}

// SubResourceWriter writes a subresource like the status of a resource.
type SubResourceWriter interface {
	client.SubResourceWriter
}

type EventRecorder interface {
	Event(object runtime.Object, eventtype, reason, message string)
}

type Step interface {
	doguv3steps.Step
}
