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

// read returns the entry whose from range contains the installed version and whose to version is the target, or the zero value if there is none.
//
// An error wraps ErrInvalidDescriptor if the file cannot be parsed or its entries are ambiguous.
func (r chartUpgradeReader) read(ctx context.Context, dogu *v3beta1.Dogu) (chartUpgrade, error) {
	change, err := r.detector.Detect(ctx, dogu)
	if err != nil {
		return chartUpgrade{}, fmt.Errorf("failed to detect version change of dogu %q: %w", dogu.Name, err)
	}

	if change.Kind != Upgrade {
		return chartUpgrade{}, nil
	}

	data, found, err := r.charts.DoguUpgrades(ctx, dogu)
	if err != nil {
		return chartUpgrade{}, fmt.Errorf("failed to read %s of dogu %q: %w", doguUpgradesFileName, dogu.Name, err)
	}

	if !found {
		return chartUpgrade{}, nil
	}

	entry, err := entryForUpgrade(data, change)
	if err != nil {
		return chartUpgrade{}, fmt.Errorf("%w of dogu %q: %w", ErrInvalidDescriptor, dogu.Name, err)
	}

	return entry, nil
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
	step, found, err := findStep(steps, installed)
	if err != nil {
		return chartUpgrade{}, fmt.Errorf("failed to find the upgrade step in %s: %w", doguUpgradesFileName, err)
	}
	if !found || !step.to.Equal(target) {
		return chartUpgrade{}, nil
	}

	return file.Upgrades[step.index], nil
}
