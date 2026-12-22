package upgrade

import (
	"errors"
	"fmt"

	"github.com/Masterminds/semver/v3"
	"github.com/cloudogu/dogu-lib/doguv3"
)

var (
	// ErrNoUpgradePath means the upgrade descriptor does not allow the upgrade from the installed to the target version.
	ErrNoUpgradePath = errors.New("no upgrade path")
	// ErrInvalidDescriptor means the upgrade descriptor cannot be parsed or isn't explicit.
	ErrInvalidDescriptor = errors.New("invalid upgrade descriptor")
)

// pathStep is a parsed mandatory upgrade of the upgrade path.
type pathStep struct {
	from *semver.Constraints
	to   *semver.Constraints
	// toText is the to version or range as written in the upgrade path.
	toText string
	// index is the position of the entry in the upgrade path.
	index int
}

// ValidatePath checks whether the upgrade from the installed to the target version is allowed by the upgrade path of the target version.
// The upgrade path only lists mandatory upgrades; an upgrade no mandatory upgrade is due for is a simple upgrade and allowed.
//
// A mandatory upgrade is due if the installed version lies in its from range and the target version does not.
// Then the target version has to lie in its to range, otherwise the upgrade is refused with the to range as the next upgrade.
func ValidatePath(installed, target string, upgrades []doguv3.Upgrade) error {
	if len(upgrades) == 0 {
		return nil
	}

	installedVersion, err := semver.NewVersion(installed)
	if err != nil {
		return fmt.Errorf("failed to parse installed version %q: %w", installed, err)
	}

	targetVersion, err := semver.NewVersion(target)
	if err != nil {
		return fmt.Errorf("failed to parse target version %q: %w", target, err)
	}

	steps, err := parseSteps(upgrades)
	if err != nil {
		return fmt.Errorf("%w: failed to parse upgrade descriptor: %w", ErrInvalidDescriptor, err)
	}

	step, applies, err := applyingStep(steps, installedVersion, targetVersion)
	if err != nil {
		return fmt.Errorf("%w: failed to find upgrade step: %w", ErrInvalidDescriptor, err)
	}

	if !applies || step.to.Check(targetVersion) {
		return nil
	}

	return fmt.Errorf("%w: upgrade from %s to %s first", ErrNoUpgradePath, installed, describeTo(step.toText))
}

// applyingStep returns the mandatory upgrade that is due: the installed version lies in its from range and the target version does not.
func applyingStep(steps []pathStep, installed, target *semver.Version) (pathStep, bool, error) {
	step, found, err := findStep(steps, installed)
	if err != nil || !found || step.from.Check(target) {
		return pathStep{}, false, err
	}

	return step, true, nil
}

// describeTo names the to version or range of a mandatory upgrade as upgrade target.
func describeTo(to string) string {
	if _, err := semver.NewVersion(to); err == nil {
		return to
	}

	return "a version in " + to
}

func parseSteps(upgrades []doguv3.Upgrade) ([]pathStep, error) {
	steps := make([]pathStep, 0, len(upgrades))
	for index, upgrade := range upgrades {
		from, err := newRange(upgrade.From)
		if err != nil {
			return nil, fmt.Errorf("failed to parse from range %q: %w", upgrade.From, err)
		}

		to, err := newRange(upgrade.To)
		if err != nil {
			return nil, fmt.Errorf("failed to parse to range %q: %w", upgrade.To, err)
		}

		steps = append(steps, pathStep{from: from, to: to, toText: upgrade.To, index: index})
	}

	return steps, nil
}

// newRange parses a version range of the upgrade path. A single version is a range of exactly this version.
// Pre-releases count like any other version, so that an installed pre-release cannot skip a mandatory upgrade.
func newRange(text string) (*semver.Constraints, error) {
	constraints, err := semver.NewConstraint(text)
	if err != nil {
		return nil, err
	}

	constraints.IncludePrerelease = true
	return constraints, nil
}

// findStep returns the entry whose From range contains the version. Several matching entries make the path ambiguous.
func findStep(steps []pathStep, version *semver.Version) (pathStep, bool, error) {
	var match pathStep
	found := false

	for _, step := range steps {
		if !step.from.Check(version) {
			continue
		}

		if found {
			return pathStep{}, false, fmt.Errorf("version %s matches the from ranges %q and %q", version, match.from, step.from)
		}

		match, found = step, true
	}

	return match, found, nil
}
