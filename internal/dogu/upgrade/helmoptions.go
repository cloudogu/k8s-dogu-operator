package upgrade

import (
	"context"
	"fmt"
	"time"

	"github.com/Masterminds/semver/v3"
	"github.com/cloudogu/dogu-lib/doguv3"
	"github.com/cloudogu/k8s-dogu-lib/v3/api/v3beta1"
	"gopkg.in/yaml.v3"
)

const doguUpgradesFileName = "dogu-upgrade.yaml"

// HelmOptions are the options of the Helm operation that applies an upgrade. A zero value option is not set.
type HelmOptions struct {
	// Timeout is the time Helm waits for the upgrade, including its hooks.
	Timeout time.Duration
}

// chartUpgrade is an entry of the upgrade file of a chart. Unknown fields, such as scaleSelectors, are ignored.
type chartUpgrade struct {
	From        string `yaml:"from"`
	To          string `yaml:"to"`
	IsMigration bool   `yaml:"isMigration"`
	HelmTimeout string `yaml:"helmTimeout"`
}

type chartUpgrades struct {
	Upgrades []chartUpgrade `yaml:"upgrades"`
}

// HelmOptionsReader reads the Helm options of an outstanding upgrade from the upgrade file of the target chart.
// The dogu registry derives its upgrade descriptor from the same file, so the path is not validated again here.
type HelmOptionsReader struct {
	detector ChangeDetector
	charts   doguUpgradesReader
}

func NewHelmOptionsReader(detector ChangeDetector, charts doguUpgradesReader) *HelmOptionsReader {
	return &HelmOptionsReader{detector: detector, charts: charts}
}

// HelmOptions returns the options of the entry the upgrade follows. Without upgrade, upgrade path or matching entry there are none.
func (r *HelmOptionsReader) HelmOptions(ctx context.Context, dogu *v3beta1.Dogu) (HelmOptions, error) {
	change, err := r.detector.Detect(ctx, dogu)
	if err != nil {
		return HelmOptions{}, fmt.Errorf("failed to detect version change of dogu %q: %w", dogu.Name, err)
	}

	if change.Kind != Upgrade {
		return HelmOptions{}, nil
	}

	entry, found, err := r.followedEntry(ctx, dogu, change)
	if err != nil || !found || entry.HelmTimeout == "" {
		return HelmOptions{}, err
	}

	timeout, err := time.ParseDuration(entry.HelmTimeout)
	if err != nil {
		return HelmOptions{}, fmt.Errorf("invalid helmTimeout %q in %s of dogu %q: %w", entry.HelmTimeout, doguUpgradesFileName, dogu.Name, err)
	}

	return HelmOptions{Timeout: timeout}, nil
}

// followedEntry returns the entry whose from range contains the installed version and that reaches the target version.
func (r *HelmOptionsReader) followedEntry(ctx context.Context, dogu *v3beta1.Dogu, change Change) (chartUpgrade, bool, error) {
	data, found, err := r.charts.DoguUpgrades(ctx, dogu)
	if err != nil {
		return chartUpgrade{}, false, fmt.Errorf("failed to read %s of dogu %q: %w", doguUpgradesFileName, dogu.Name, err)
	}
	if !found {
		return chartUpgrade{}, false, nil
	}

	file := chartUpgrades{}
	if err = yaml.Unmarshal(data, &file); err != nil {
		return chartUpgrade{}, false, fmt.Errorf("failed to parse %s of dogu %q: %w", doguUpgradesFileName, dogu.Name, err)
	}

	steps, err := parseSteps(toDescriptor(file.Upgrades))
	if err != nil {
		return chartUpgrade{}, false, fmt.Errorf("failed to parse %s of dogu %q: %w", doguUpgradesFileName, dogu.Name, err)
	}

	// The detector reports an upgrade only between valid semantic versions.
	installed, _ := semver.NewVersion(change.Installed)
	target, _ := semver.NewVersion(change.Target)
	step, found, err := findStep(steps, installed)
	if err != nil {
		return chartUpgrade{}, false, fmt.Errorf("failed to find the upgrade step in %s of dogu %q: %w", doguUpgradesFileName, dogu.Name, err)
	}
	if !found || !reaches(step, target) {
		return chartUpgrade{}, false, nil
	}

	return file.Upgrades[step.index], true, nil
}

func toDescriptor(entries []chartUpgrade) []doguv3.Upgrade {
	upgrades := make([]doguv3.Upgrade, len(entries))
	for i, entry := range entries {
		upgrades[i] = doguv3.Upgrade{From: entry.From, To: entry.To, IsMigration: entry.IsMigration}
	}

	return upgrades
}
