package upgrade

import (
	"context"
	"fmt"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/values"
)

// ValuesAssembler adds the upgrade value to the regular values, so a chart can template its upgrade migration, such as
// jobs started by Helm hooks, and select it by the versions. The chart is told to migrate only if a mandatory upgrade with
// migration of the upgrade path of the target chart is due; a simple upgrade or a mandatory upgrade without migration
// deploys like any other change. The operator owns the key, so it overrides the dogu's own values. The value
// is reset once Flux deployed the target version, because the change is gone then.
type ValuesAssembler struct {
	assembler valueAssembler
	upgrades  chartUpgradeReader
}

// NewValuesAssembler creates a ValuesAssembler.
func NewValuesAssembler(assembler valueAssembler, detector ChangeDetector, charts doguUpgradesReader) *ValuesAssembler {
	return &ValuesAssembler{assembler: assembler, upgrades: chartUpgradeReader{detector: detector, charts: charts}}
}

// Assemble returns the regular values with the upgrade value, which always exists, so a chart needs no nil checks.
//
// An error wraps ErrInvalidDescriptor if the upgrade file of the target chart cannot be parsed or its entries are ambiguous.
func (a *ValuesAssembler) Assemble(ctx context.Context, cr *v3beta1.Dogu, valuesMeta, runtimePatchTemplate []byte) (values.Values, error) {
	result, err := a.assembler.Assemble(ctx, cr, valuesMeta, runtimePatchTemplate)
	if err != nil {
		return nil, fmt.Errorf("failed to assemble values: %w", err)
	}

	upgrade, err := a.upgrades.read(ctx, cr)
	if err != nil {
		return nil, err
	}

	upgradeValue := values.Values{
		"isMigration": false,
		"from":        "",
		"to":          "",
	}

	if upgrade.IsMigration {
		upgradeValue = values.Values{
			"isMigration": true,
			"from":        upgrade.installed,
			"to":          upgrade.target,
		}
	}

	result[values.UpgradeKey] = upgradeValue

	return result, nil
}
