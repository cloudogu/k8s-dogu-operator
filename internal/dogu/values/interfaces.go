package values

import (
	"context"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
)

// chartFiles reads the value files of the chart the dogu refers to.
type chartFiles interface {
	DoguMetaValues(ctx context.Context, doguResource *v3beta1.Dogu) ([]byte, bool, error)
	RuntimePatchTemplate(ctx context.Context, doguResource *v3beta1.Dogu) ([]byte, bool, error)
}

// valueAssembler assembles the values of a dogu from the value files of its chart.
type valueAssembler interface {
	Assemble(ctx context.Context, cr *v3beta1.Dogu, valuesMeta, runtimePatchTemplate []byte) (Values, error)
}
