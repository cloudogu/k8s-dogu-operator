package charts

import (
	"context"
	"fmt"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// DoguRenderer renders the chart of a dogu with the values the dogu gets, i.e. as its HelmRelease would deploy it.
type DoguRenderer struct {
	resolver valuesResolver
	renderer chartRenderer
}

// NewDoguRenderer creates a DoguRenderer that resolves the values with the given resolver and renders the given chart with them.
func NewDoguRenderer(resolver valuesResolver, renderer chartRenderer) *DoguRenderer {
	return &DoguRenderer{resolver: resolver, renderer: renderer}
}

// Render returns the objects the chart of the dogu renders with the values the dogu gets.
func (r *DoguRenderer) Render(ctx context.Context, dogu *v3beta1.Dogu) ([]*unstructured.Unstructured, error) {
	doguValues, err := r.resolver.Resolve(ctx, dogu)
	if err != nil {
		return nil, err
	}

	rendered, err := r.renderer.Render(ctx, dogu, doguValues)
	if err != nil {
		return nil, fmt.Errorf("failed to render chart: %w", err)
	}

	return rendered, nil
}
