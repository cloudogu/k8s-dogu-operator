package upgrade

import (
	"context"
	"fmt"

	"github.com/Masterminds/semver/v3"
	"github.com/cloudogu/dogu-lib/doguv3"
	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"
)

const doguUpgradesFileName = "dogu-upgrade.yaml"

// chartUpgrades is the upgrade file of a dogu chart.
type chartUpgrades struct {
	Upgrades []chartUpgrade `json:"upgrades"`
}

// chartUpgrade is an entry of the upgrade file of a chart.
type chartUpgrade struct {
	From           string                 `json:"from"`
	To             string                 `json:"to"`
	IsMigration    bool                   `json:"isMigration"`
	HelmTimeout    string                 `json:"helmTimeout"`
	ScaleSelectors []metav1.LabelSelector `json:"scaleSelectors"`
}

// chartUpgradeReader reads the entry of the upgrade file of the target chart that performs the outstanding upgrade of a dogu.
type chartUpgradeReader struct {
	detector ChangeDetector
	charts   doguUpgradesReader
}

// chartUpgradeResult is the result of reading the upgrade file of the target chart for the version change of a dogu.
type chartUpgradeResult struct {
	// chartUpgrade is the entry of the mandatory upgrade that is due. It is the zero value for a simple upgrade,
	// which no mandatory upgrade is due for, and if the dogu is not upgraded.
	chartUpgrade
	// installed and target are the versions of the upgrade, so callers need not detect the change a second time.
	installed, target string
}

// read returns the mandatory upgrade that is due for the outstanding upgrade of the dogu if its to range contains the target version.
//
// An error wraps ErrInvalidDescriptor if the file cannot be parsed or its entries are ambiguous.
func (r chartUpgradeReader) read(ctx context.Context, dogu *v3beta1.Dogu) (chartUpgradeResult, error) {
	change, err := r.detector.Detect(ctx, dogu)
	if err != nil {
		return chartUpgradeResult{}, fmt.Errorf("failed to detect version change of dogu %q: %w", dogu.Name, err)
	}

	upgrade := chartUpgradeResult{installed: change.Installed, target: change.Target}
	if change.Kind != Upgrade {
		return upgrade, nil
	}

	data, found, err := r.charts.DoguUpgrades(ctx, dogu)
	if err != nil {
		return chartUpgradeResult{}, fmt.Errorf("failed to read %s of dogu %q: %w", doguUpgradesFileName, dogu.Name, err)
	}

	if !found {
		return upgrade, nil
	}

	upgrade.chartUpgrade, err = entryForUpgrade(data, change)
	if err != nil {
		return chartUpgradeResult{}, fmt.Errorf("%w of dogu %q: %w", ErrInvalidDescriptor, dogu.Name, err)
	}

	return upgrade, nil
}

func entryForUpgrade(data []byte, change Change) (chartUpgrade, error) {
	file := chartUpgrades{}
	if err := yaml.Unmarshal(data, &file); err != nil {
		return chartUpgrade{}, fmt.Errorf("failed to parse %s: %w", doguUpgradesFileName, err)
	}

	// The entries are converted to reuse the path logic of the upgrade validation.
	upgrades := make([]doguv3.Upgrade, len(file.Upgrades))
	for i, entry := range file.Upgrades {
		upgrades[i] = doguv3.Upgrade{From: entry.From, To: entry.To, IsMigration: entry.IsMigration}
	}

	steps, err := parseSteps(upgrades)
	if err != nil {
		return chartUpgrade{}, fmt.Errorf("failed to parse %s: %w", doguUpgradesFileName, err)
	}

	// The detector reports an upgrade only between valid semantic versions.
	installed, _ := semver.NewVersion(change.Installed)
	target, _ := semver.NewVersion(change.Target)
	step, applies, err := applyingStep(steps, installed, target)
	if err != nil {
		return chartUpgrade{}, fmt.Errorf("failed to find the upgrade step in %s: %w", doguUpgradesFileName, err)
	}
	if !applies || !step.to.Check(target) {
		return chartUpgrade{}, nil
	}

	return file.Upgrades[step.index], nil
}
