package charts

import (
	"bytes"
	"context"
	"fmt"
	"sync"

	"github.com/cloudogu/dogu-lib/doguv3"
	"github.com/cloudogu/dogu-lib/doguv3/doguchart"
	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/values"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/flux"
	chartcommon "helm.sh/helm/v4/pkg/chart/common"
	"helm.sh/helm/v4/pkg/chart/v2/loader"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// cachedArtifact holds a downloaded chart archive and the artifact digest it was fetched for.
type cachedArtifact struct {
	data   []byte
	digest string
}

type releaseResolver interface {
	ResolveOperation(ctx context.Context, name, namespace string) (flux.ReleaseOperation, error)
}

// Service is the dogu-keyed facade over the dogu chart. It owns a per-dogu cache of the downloaded
// chart archive bytes (keyed by the dogu's NamespacedName, invalidated when the artifact digest
// changes). Each access parses a fresh chart from the cached bytes so that dependency processing,
// which mutates the chart in place, never corrupts a shared instance.
type Service struct {
	loader     ChartProvider
	restConfig *rest.Config
	caps       *chartcommon.Capabilities
	resolver   releaseResolver

	mu        sync.Mutex
	artifacts map[client.ObjectKey]cachedArtifact
}

// NewService creates a Service.
func NewService(loader ChartProvider, restConfig *rest.Config, caps *chartcommon.Capabilities, resolver releaseResolver) *Service {
	return &Service{
		loader:     loader,
		restConfig: restConfig,
		caps:       caps,
		resolver:   resolver,
		artifacts:  make(map[client.ObjectKey]cachedArtifact),
	}
}

// Render renders the dogu's chart server-side against the cluster and returns the uninterpreted objects.
func (s *Service) Render(ctx context.Context, doguResource *v3beta1.Dogu, values map[string]any) ([]*unstructured.Unstructured, error) {
	op, err := s.resolver.ResolveOperation(ctx, doguResource.Spec.Name, doguResource.Namespace)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve release operation: %w", err)
	}

	c, err := s.chartFor(ctx, doguResource)
	if err != nil {
		return nil, err
	}

	return c.render(values, s.restConfig, op)
}

// ValidateValues validates the values against the chart's values.schema.json only. It performs no
// rendering and needs no cluster access.
func (s *Service) ValidateValues(ctx context.Context, doguResource *v3beta1.Dogu, values map[string]any) error {
	c, err := s.chartFor(ctx, doguResource)
	if err != nil {
		return err
	}

	return c.validateValues(values)
}

// RuntimePatchTemplate returns the raw runtime patch template file from the chart, if present. The bool
// reports whether the file exists.
func (s *Service) RuntimePatchTemplate(ctx context.Context, doguResource *v3beta1.Dogu) ([]byte, bool, error) {
	chart, err := s.chartFor(ctx, doguResource)
	if err != nil {
		return nil, false, err
	}

	for _, file := range chart.raw.Files {
		if file.Name == values.RuntimePatchTemplateFileName {
			return file.Data, true, nil
		}
	}

	return nil, false, nil
}

// DoguUpgrades returns the raw upgrade file from the chart root, which describes the upgrade path of the dogu, if present.
// The bool reports whether the file exists.
func (s *Service) DoguUpgrades(ctx context.Context, doguResource *v3beta1.Dogu) ([]byte, bool, error) {
	chart, err := s.chartFor(ctx, doguResource)
	if err != nil {
		return nil, false, err
	}

	for _, file := range chart.raw.Files {
		if file.Name == doguUpgradesFileName {
			return file.Data, true, nil
		}
	}

	return nil, false, nil
}

// DoguMetaValues returns the raw dogu-meta-values file from the chart, if present. The bool
// reports whether the file exists.
func (s *Service) DoguMetaValues(ctx context.Context, doguResource *v3beta1.Dogu) ([]byte, bool, error) {
	chart, err := s.chartFor(ctx, doguResource)
	if err != nil {
		return nil, false, err
	}

	valuesMeta, found := chart.getDoguValuesMeta()

	return valuesMeta, found, nil
}

// AppVersion returns the appVersion from the Chart.yaml of the dogu's chart, empty if the chart does not set one.
func (s *Service) AppVersion(ctx context.Context, doguResource *v3beta1.Dogu) (string, error) {
	chart, err := s.chartFor(ctx, doguResource)
	if err != nil {
		return "", err
	}

	return chart.raw.Metadata.AppVersion, nil
}

// HasMigrationJob reports whether the chart's default values contain the migrationJob key,
// i.e. whether the chart ships migration jobs for a v2 to v3 migration.
func (s *Service) HasMigrationJob(ctx context.Context, doguResource *v3beta1.Dogu) (bool, error) {
	chart, err := s.chartFor(ctx, doguResource)
	if err != nil {
		return false, fmt.Errorf("failed to get chart for dogu %s: %w", doguResource.Spec.Name, err)
	}

	_, found := chart.raw.Values[values.MigrationJobKey]

	return found, nil
}

// Descriptor derives the descriptor of the dogu version whose chart is currently cached.
// Namespace, chart URL and publication time do not come from the chart itself but from the dogu resource and
// the OCIRepository.
func (s *Service) Descriptor(ctx context.Context, doguResource *v3beta1.Dogu) (*doguv3.Descriptor, error) {
	archive, err := s.archiveFor(ctx, doguResource)
	if err != nil {
		return nil, err
	}

	source, err := s.loader.ArtifactSource(ctx, doguResource)
	if err != nil {
		return nil, fmt.Errorf("failed to get chart artifact source: %w", err)
	}

	desc, err := doguchart.ReadDescriptor(archive, doguchart.Source{
		DoguNamespace: doguResource.Spec.DoguNamespace,
		ChartURL:      source.ChartURL,
		PublishedAt:   source.PublishedAt,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to derive descriptor of dogu %s: %w", doguResource.Spec.Name, err)
	}

	return desc, nil
}

// Evict drops a dogu's cached chart. Call it when the delete-finalizer runs so the cache does not grow
// unbounded across the operator's lifetime.
func (s *Service) Evict(doguResource *v3beta1.Dogu) {
	key := client.ObjectKeyFromObject(doguResource)

	s.mu.Lock()
	delete(s.artifacts, key)
	s.mu.Unlock()
}

// chartFor returns a freshly parsed chart for the dogu. The underlying archive bytes are cached and
// only re-downloaded when the artifact digest changes, but the chart is parsed new on every call so
// callers receive an independently mutable instance (dependency processing mutates it in place).
func (s *Service) chartFor(ctx context.Context, doguResource *v3beta1.Dogu) (*chart, error) {
	data, err := s.archiveFor(ctx, doguResource)
	if err != nil {
		return nil, err
	}

	raw, err := loader.LoadArchive(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("failed to parse chart archive: %w", err)
	}

	return &chart{
		raw:  raw,
		ref:  releaseRefFor(doguResource),
		caps: s.caps,
	}, nil
}

// archiveFor returns the raw chart archive bytes of the dogu from the cache, downloading them only
// when the artifact digest has changed.
func (s *Service) archiveFor(ctx context.Context, doguResource *v3beta1.Dogu) ([]byte, error) {
	digest, err := s.loader.ArtifactDigest(ctx, doguResource)
	if err != nil {
		return nil, fmt.Errorf("failed to get chart artifact digest: %w", err)
	}

	return s.artifactBytes(ctx, doguResource, client.ObjectKeyFromObject(doguResource), digest)
}

// artifactBytes returns the cached chart archive bytes for the dogu, downloading and caching them
// when the cache is empty or the artifact digest has changed.
func (s *Service) artifactBytes(ctx context.Context, doguResource *v3beta1.Dogu, key client.ObjectKey, digest string) ([]byte, error) {
	s.mu.Lock()
	if cached, ok := s.artifacts[key]; ok && cached.digest == digest {
		s.mu.Unlock()

		return cached.data, nil
	}

	// Unlock while downloading chart
	s.mu.Unlock()

	data, err := s.loader.GetChartArchive(ctx, doguResource)
	if err != nil {
		return nil, fmt.Errorf("failed to get chart archive: %w", err)
	}

	s.mu.Lock()
	s.artifacts[key] = cachedArtifact{data: data, digest: digest}
	s.mu.Unlock()

	return data, nil
}

// releaseRefFor derives the Helm release identity for a dogu.
func releaseRefFor(doguResource *v3beta1.Dogu) ReleaseRef {
	return ReleaseRef{Name: doguResource.Name, Namespace: doguResource.Namespace}
}
