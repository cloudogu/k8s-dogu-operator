package charts

import (
	"context"
	"testing"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/values"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func resolvedValues(vals values.Values, err error) *mockValuesResolver {
	return &mockValuesResolver{
		ResolveFunc: func(context.Context, *v3beta1.Dogu) (values.Values, error) {
			return vals, err
		},
	}
}

func Test_DoguRenderer_Render(t *testing.T) {
	ctx := context.Background()
	dogu := testDogu("ecosystem", "cas")

	t.Run("renders the chart with the resolved values", func(t *testing.T) {
		rendered := []*unstructured.Unstructured{{Object: map[string]any{"kind": "Deployment"}}}
		chart := &mockChartRenderer{
			RenderFunc: func(context.Context, *v3beta1.Dogu, map[string]any) ([]*unstructured.Unstructured, error) {
				return rendered, nil
			},
		}

		got, err := NewDoguRenderer(resolvedValues(values.Values{"image": "nginx:2.0.0"}, nil), chart).Render(ctx, dogu)

		require.NoError(t, err)
		assert.Equal(t, rendered, got)
		require.Len(t, chart.RenderCalls(), 1)
		assert.Same(t, dogu, chart.RenderCalls()[0].DoguResource)
		assert.Equal(t, map[string]any{"image": "nginx:2.0.0"}, chart.RenderCalls()[0].DoguValues)
	})

	t.Run("fails to resolve the values", func(t *testing.T) {
		chart := &mockChartRenderer{}

		_, err := NewDoguRenderer(resolvedValues(nil, assert.AnError), chart).Render(ctx, dogu)

		require.ErrorIs(t, err, assert.AnError)
		assert.Empty(t, chart.RenderCalls())
	})

	t.Run("fails to render the chart", func(t *testing.T) {
		chart := &mockChartRenderer{
			RenderFunc: func(context.Context, *v3beta1.Dogu, map[string]any) ([]*unstructured.Unstructured, error) {
				return nil, assert.AnError
			},
		}

		_, err := NewDoguRenderer(resolvedValues(values.Values{}, nil), chart).Render(ctx, dogu)

		require.ErrorIs(t, err, assert.AnError)
		assert.ErrorContains(t, err, "failed to render chart")
	})
}
