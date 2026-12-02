package upgrade

import (
	"context"
	"fmt"
	"time"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
)

// HelmOptions are the options of the Helm operation that applies an upgrade. A zero value option is not set.
type HelmOptions struct {
	// Timeout is the time Helm waits for the upgrade, including its hooks.
	Timeout time.Duration
}

// HelmOptionsReader reads the Helm options of an outstanding upgrade from the upgrade file of the target chart.
// The dogu registry derives its upgrade descriptor from the same file, so the path is not validated again here.
type HelmOptionsReader struct {
	upgrades chartUpgradeReader
}

func NewHelmOptionsReader(detector ChangeDetector, charts doguUpgradesReader) *HelmOptionsReader {
	return &HelmOptionsReader{upgrades: chartUpgradeReader{detector: detector, charts: charts}}
}

// HelmOptions returns the options of the entry that performs the upgrade. Without upgrade, upgrade file or such an entry there are none.
//
// An error wraps ErrInvalidDescriptor if the upgrade file or its helm timeout is invalid.
func (r *HelmOptionsReader) HelmOptions(ctx context.Context, dogu *v3beta1.Dogu) (HelmOptions, error) {
	entry, err := r.upgrades.read(ctx, dogu)
	if err != nil || entry.HelmTimeout == "" {
		return HelmOptions{}, err
	}

	timeout, err := time.ParseDuration(entry.HelmTimeout)
	if err != nil {
		return HelmOptions{}, fmt.Errorf("%w: invalid helmTimeout %q in %s of dogu %q: %w", ErrInvalidDescriptor, entry.HelmTimeout, doguUpgradesFileName, dogu.Name, err)
	}

	return HelmOptions{Timeout: timeout}, nil
}
