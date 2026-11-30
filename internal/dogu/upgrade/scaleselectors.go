package upgrade

import (
	"context"
	"fmt"

	"github.com/Masterminds/semver/v3"
	"github.com/cloudogu/dogu-lib/doguv3"
	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"github.com/cloudogu/k8s-dogu-operator/v3/internal/logging"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"sigs.k8s.io/yaml"
)

// upgradeDescriptorFile is the upgrade descriptor file of a dogu chart.
type upgradeDescriptorFile struct {
	Upgrades []upgradeDescriptorEntry `json:"upgrades"`
}

type upgradeDescriptorEntry struct {
	From        string `json:"from"`
	To          string `json:"to"`
	IsMigration bool   `json:"isMigration"`
	// ScaleSelectors select the workloads of the dogu that are scaled to zero before the upgrade.
	// Without selectors nothing is scaled; a single empty selector {} selects all Deployments and StatefulSets of the dogu.
	ScaleSelectors []metav1.LabelSelector `json:"scaleSelectors"`
}

// ScaleSelectorReader reads the selectors of the workloads to scale down before an upgrade from the upgrade descriptor of the target chart.
type ScaleSelectorReader struct {
	detector ChangeDetector
	charts   UpgradeDescriptorReader
}

// NewScaleSelectorReader creates a ScaleSelectorReader.
func NewScaleSelectorReader(detector ChangeDetector, charts UpgradeDescriptorReader) *ScaleSelectorReader {
	return &ScaleSelectorReader{detector: detector, charts: charts}
}

// ScaleSelectors returns the scale selectors of the descriptor entry that leads from the installed to the target version.
// Without descriptor, matching entry or selectors, it returns no selectors, so nothing is scaled.
//
// An error wraps ErrInvalidDescriptor if the descriptor cannot be parsed, its entries are ambiguous or a selector is invalid.
func (r *ScaleSelectorReader) ScaleSelectors(ctx context.Context, dogu *v3beta1.Dogu) ([]labels.Selector, error) {
	change, err := r.detector.Detect(ctx, dogu)
	if err != nil {
		return nil, fmt.Errorf("failed to detect version change of dogu %q: %w", dogu.Name, err)
	}

	data, found, err := r.charts.UpgradeDescriptor(ctx, dogu)
	if err != nil {
		return nil, fmt.Errorf("failed to read upgrade descriptor of dogu %q: %w", dogu.Name, err)
	}

	if !found {
		logging.Debug(ctx, "Scaling no workloads before the upgrade because the chart has no upgrade descriptor", "dogu", dogu.Name)
		return nil, nil
	}

	entry, found, err := findEntry(data, change.Installed, change.Target)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidDescriptor, err)
	}

	if !found {
		logging.Debug(ctx, "Scaling no workloads before the upgrade because no upgrade descriptor entry leads from the installed to the target version", "dogu", dogu.Name, "installed", change.Installed, "target", change.Target)
		return nil, nil
	}

	if len(entry.ScaleSelectors) == 0 {
		logging.Debug(ctx, "Scaling no workloads before the upgrade because the upgrade descriptor entry has no scale selectors", "dogu", dogu.Name, "installed", change.Installed)
		return nil, nil
	}

	selectors := make([]labels.Selector, 0, len(entry.ScaleSelectors))
	for i := range entry.ScaleSelectors {
		selector, err := metav1.LabelSelectorAsSelector(&entry.ScaleSelectors[i])
		if err != nil {
			return nil, fmt.Errorf("%w: invalid scale selector of the entry from %q: %w", ErrInvalidDescriptor, entry.From, err)
		}

		selectors = append(selectors, selector)
	}

	return selectors, nil
}

// findEntry returns the descriptor entry whose From range contains the installed version and whose To version is the target.
// An upgrade within the From range of an entry does not perform the upgrade step to its To version, so it has no entry.
func findEntry(data []byte, installed, target string) (upgradeDescriptorEntry, bool, error) {
	parsed := upgradeDescriptorFile{}
	if err := yaml.Unmarshal(data, &parsed); err != nil {
		return upgradeDescriptorEntry{}, false, fmt.Errorf("failed to parse upgrade descriptor: %w", err)
	}

	// The entries are converted to reuse the path logic of the upgrade validation.
	upgrades := make([]doguv3.Upgrade, 0, len(parsed.Upgrades))
	for _, entry := range parsed.Upgrades {
		upgrades = append(upgrades, doguv3.Upgrade{From: entry.From, To: entry.To, IsMigration: entry.IsMigration})
	}

	steps, err := parseSteps(upgrades)
	if err != nil {
		return upgradeDescriptorEntry{}, false, fmt.Errorf("failed to parse upgrade descriptor: %w", err)
	}

	installedVersion, err := semver.NewVersion(installed)
	if err != nil {
		return upgradeDescriptorEntry{}, false, fmt.Errorf("failed to parse installed version %q: %w", installed, err)
	}

	targetVersion, err := semver.NewVersion(target)
	if err != nil {
		return upgradeDescriptorEntry{}, false, fmt.Errorf("failed to parse target version %q: %w", target, err)
	}

	step, found, err := findStep(steps, installedVersion)
	if err != nil || !found || !step.to.Equal(targetVersion) {
		return upgradeDescriptorEntry{}, false, err
	}

	return parsed.Upgrades[step.index], true, nil
}
