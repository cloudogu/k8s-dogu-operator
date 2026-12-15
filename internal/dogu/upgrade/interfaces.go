package upgrade

import (
	"context"

	"github.com/cloudogu/dogu-lib/doguv3"
	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/values"
)

type ChangeDetector interface {
	Detect(ctx context.Context, dogu *v3beta1.Dogu) (Change, error)
}

type DoguRegistryReader interface {
	Get(ctx context.Context, doguIdentifier doguv3.Identifier) (*doguv3.Descriptor, error)
}

type valueAssembler interface {
	Assemble(ctx context.Context, cr *v3beta1.Dogu, valuesMeta, runtimePatchTemplate []byte) (values.Values, error)
}

// doguUpgradesReader reads the upgrade file of the chart the dogu currently refers to.
type doguUpgradesReader interface {
	DoguUpgrades(ctx context.Context, dogu *v3beta1.Dogu) ([]byte, bool, error)
}
