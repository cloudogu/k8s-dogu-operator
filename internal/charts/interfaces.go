package charts

import (
	"context"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/values"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type ChartProvider interface {
	// ArtifactDigest returns the current OCIRepository artifact digest for the dogu without
	// downloading the artifact.
	ArtifactDigest(ctx context.Context, doguResource *v3beta1.Dogu) (string, error)
	// GetChartArchive downloads the ready artifact, verifies its digest and that it is a well-formed
	// Helm chart archive, and returns the raw archive bytes. The Service caches these bytes and parses
	// a fresh, independently mutable chart per use.
	GetChartArchive(ctx context.Context, doguResource *v3beta1.Dogu) ([]byte, error)
}

// valuesResolver determines the values a dogu gets.
type valuesResolver interface {
	Resolve(ctx context.Context, dogu *v3beta1.Dogu) (values.Values, error)
}

// chartRenderer renders the chart of a dogu with the given values.
type chartRenderer interface {
	Render(ctx context.Context, doguResource *v3beta1.Dogu, doguValues map[string]any) ([]*unstructured.Unstructured, error)
}
