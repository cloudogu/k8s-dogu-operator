package upgrade

import (
	"context"
	"fmt"
	"time"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	fluxhelm "github.com/fluxcd/helm-controller/api/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// HelmOptionsModifier applies the Helm options of an outstanding upgrade, read from the upgrade file of the target chart, to the HelmRelease of a dogu.
// The dogu registry derives its upgrade descriptor from the same file, so the path is not validated again here.
type HelmOptionsModifier struct {
	upgrades chartUpgradeReader
}

func NewHelmOptionsModifier(detector ChangeDetector, charts doguUpgradesReader) *HelmOptionsModifier {
	return &HelmOptionsModifier{upgrades: chartUpgradeReader{detector: detector, charts: charts}}
}

// Modify sets the Helm options of the entry that performs the upgrade. Without upgrade, upgrade file or such an entry
// there are none, so the HelmRelease keeps its defaults.
//
// An error wraps ErrInvalidDescriptor if the upgrade file or its helm timeout is invalid.
func (m *HelmOptionsModifier) Modify(ctx context.Context, dogu *v3beta1.Dogu, release *fluxhelm.HelmRelease) error {
	timeout, err := m.helmTimeout(ctx, dogu)
	if err != nil {
		return fmt.Errorf("failed to read the helm options of the upgrade: %w", err)
	}

	if timeout > 0 {
		release.Spec.Upgrade.Timeout = &metav1.Duration{Duration: timeout}
	}

	return nil
}

// helmTimeout returns the time Helm waits for the upgrade, including its hooks. Zero means the entry sets none.
func (m *HelmOptionsModifier) helmTimeout(ctx context.Context, dogu *v3beta1.Dogu) (time.Duration, error) {
	upgrade, err := m.upgrades.read(ctx, dogu)
	if err != nil || upgrade.HelmTimeout == "" {
		return 0, err
	}

	timeout, err := time.ParseDuration(upgrade.HelmTimeout)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid helmTimeout %q in %s of dogu %q: %w", ErrInvalidDescriptor, upgrade.HelmTimeout, doguUpgradesFileName, dogu.Name, err)
	}

	return timeout, nil
}
