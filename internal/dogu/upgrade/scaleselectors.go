package upgrade

import (
	"context"
	"fmt"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/logging"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

// ScaleSelectorReader reads the selectors of the workloads to scale down before an upgrade from the upgrade file of the target chart.
type ScaleSelectorReader struct {
	upgrades chartUpgradeReader
}

// NewScaleSelectorReader creates a ScaleSelectorReader.
func NewScaleSelectorReader(detector ChangeDetector, charts doguUpgradesReader) *ScaleSelectorReader {
	return &ScaleSelectorReader{upgrades: chartUpgradeReader{detector: detector, charts: charts}}
}

// ScaleSelectors returns the scale selectors of the entry that performs the upgrade.
// Without upgrade, upgrade file, such an entry or selectors, it returns no selectors, so nothing is scaled.
//
// An error wraps ErrInvalidDescriptor if the upgrade file cannot be parsed, its entries are ambiguous or a selector is invalid.
func (r *ScaleSelectorReader) ScaleSelectors(ctx context.Context, dogu *v3beta1.Dogu) ([]labels.Selector, error) {
	upgrade, err := r.upgrades.read(ctx, dogu)
	if err != nil {
		return nil, err
	}

	if len(upgrade.ScaleSelectors) == 0 {
		logging.Debug(ctx, "Scaling no workloads before the upgrade because no entry of the upgrade file with scale selectors performs it", "dogu", dogu.Name, "target", dogu.Spec.Version)
		return nil, nil
	}

	selectors := make([]labels.Selector, 0, len(upgrade.ScaleSelectors))
	for i := range upgrade.ScaleSelectors {
		selector, err := metav1.LabelSelectorAsSelector(&upgrade.ScaleSelectors[i])
		if err != nil {
			return nil, fmt.Errorf("%w: invalid scale selector of the entry from %q: %w", ErrInvalidDescriptor, upgrade.From, err)
		}

		selectors = append(selectors, selector)
	}

	return selectors, nil
}
