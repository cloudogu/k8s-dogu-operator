package upgrade

import (
	"context"
	"fmt"

	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/dogu/values"
)

// ValuesAssembler adds the upgrade config to the regular values, so a chart can template its upgrade logic, such as
// jobs started by Helm hooks, and select its migration by the versions. The operator owns the key, so it overrides
// the dogu's own values. The config is reset once Flux deployed the target version, because the change is gone then.
type ValuesAssembler struct {
	assembler valueAssembler
	detector  ChangeDetector
}

// NewValuesAssembler creates a ValuesAssembler.
func NewValuesAssembler(assembler valueAssembler, detector ChangeDetector) *ValuesAssembler {
	return &ValuesAssembler{assembler: assembler, detector: detector}
}

// Assemble returns the regular values with the upgrade config, which always exists, so a chart needs no nil checks.
func (a *ValuesAssembler) Assemble(ctx context.Context, cr *v3beta1.Dogu, valuesMeta, runtimePatchTemplate []byte) (values.Values, error) {
	result, err := a.assembler.Assemble(ctx, cr, valuesMeta, runtimePatchTemplate)
	if err != nil {
		return nil, fmt.Errorf("failed to assemble values: %w", err)
	}

	change, err := a.detector.Detect(ctx, cr)
	if err != nil {
		return nil, fmt.Errorf("failed to detect version change of dogu %q: %w", cr.Name, err)
	}

	upgradeConfig := values.Values{
		"isUpgrade": false,
		"from":      "",
		"to":        "",
	}

	if change.Kind == Upgrade {
		upgradeConfig = values.Values{
			"isUpgrade": true,
			"from":      change.Installed,
			"to":        change.Target,
		}
	}

	result[values.UpgradeConfigKey] = upgradeConfig

	return result, nil
}
