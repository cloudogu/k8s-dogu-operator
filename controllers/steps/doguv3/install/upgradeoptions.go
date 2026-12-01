package install

import (
	"context"
	"fmt"

	doguv3 "github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	flux "github.com/fluxcd/helm-controller/api/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// UpgradeOptionsModifier applies the Helm options of an outstanding upgrade to the HelmRelease of a dogu.
type UpgradeOptionsModifier struct {
	reader helmOptionsReader
}

func NewUpgradeOptionsModifier(reader helmOptionsReader) *UpgradeOptionsModifier {
	return &UpgradeOptionsModifier{reader: reader}
}

func (m *UpgradeOptionsModifier) Modify(ctx context.Context, doguResource *doguv3.Dogu, release *flux.HelmRelease) error {
	options, err := m.reader.HelmOptions(ctx, doguResource)
	if err != nil {
		return fmt.Errorf("failed to read the helm options of the upgrade: %w", err)
	}

	if options.Timeout > 0 {
		release.Spec.Upgrade.Timeout = &metav1.Duration{Duration: options.Timeout}
	}

	return nil
}
