package install

import (
	"context"

	doguv3 "github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// ChartRenderer renders the chart of a dogu with the values the HelmRelease gets.
type ChartRenderer struct {
	chartService chartService
	assembler    valueAssembler
}

func NewChartRenderer(chartService chartService, assembler valueAssembler) *ChartRenderer {
	return &ChartRenderer{chartService: chartService, assembler: assembler}
}

func (cr *ChartRenderer) Render(ctx context.Context, doguResource *doguv3.Dogu) ([]*unstructured.Unstructured, error) {
	return renderChart(ctx, cr.chartService, cr.assembler, doguResource)
}
