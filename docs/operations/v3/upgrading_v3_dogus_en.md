# Upgrading v3 dogus

A v3 dogu is upgraded to a new version via `spec.version` of the dogu resource.
The dogu operator checks the upgrade, rolls it out via Flux and passes the upgrade information to the dogu's Helm chart, so that it can run its own migrations.

The examples assume the namespace `ecosystem` and use the Nexus dogu.

```bash
kubectl -n ecosystem patch dogus.v3beta1.k8s.cloudogu.com nexus --type=merge -p '{"spec":{"version":"2.0.0"}}'
```

## Process

1. **Check**: The operator checks the version change against the upgrade path the dogu registry provides for the target version.
   The result is reported in the condition `UpgradeValid`.
   A refused upgrade leaves the running dogu unchanged.
2. **Hold**: Before switching to the new chart, the operator suspends the HelmRelease (`Suspended=True` with the reason `UpgradeInProgress`).
   This keeps Flux from rolling out the new chart with the previous values.
3. **Check the chart**: The chart of the target version is loaded and validated against the dogu's configuration (condition `Valid`).
   If it is invalid, the HelmRelease stays suspended and the previous version keeps running.
4. **Roll out**: The operator sets the target version, the values with `upgradeConfig` and the Helm options of the upgrade, such as the timeout, and resumes the HelmRelease.
   Flux performs the upgrade, including the chart's Helm hooks.
5. **Reset**: Once the target version is rolled out, the operator resets `upgradeConfig`.
   This is another `helm upgrade` without upgrade context.

The progress can be followed via the conditions and events:

```bash
kubectl -n ecosystem get dogus.v3beta1.k8s.cloudogu.com nexus -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.reason}{"\n"}{end}'
kubectl -n ecosystem get events --field-selector involvedObject.name=nexus
```

The upgrade is complete when the dogu is `Ready=True` and `Healthy=True` again.

## Allowed version changes

- **Upgrade path**: An upgrade may only span one step of the upgrade path.
  If the target version is further away, the upgrade is refused with `NoUpgradePath`; the message names the version to upgrade to first.
  A dogu without upgrade path allows every upgrade.
- **Downgrades** to an older version are refused with `DowngradeNotAllowed`.
- **Invalid versions** that are not semantic versions are refused with `InvalidVersion`.
- **Dev charts** are not checked against the dogu registry (`UpgradeValid=True` with the reason `UpgradeValidationSkipped`), see [Dev charts for v3 dogus](../../development/dogu_v3_dev_charts_en.md).

A refused version change is withdrawn by setting `spec.version` back to the installed version.

## Stopped and paused dogus

- **Stopped**: The upgrade is checked and prepared, but only rolled out on the next start.
  Until then, the dogu reports `UpdatePending=True`.
- **Paused**: During the pause, the upgrade is neither checked nor prepared.
  It is processed like any other change after the pause ends.

If a dogu is stopped after the target version is rolled out but before `upgradeConfig` is reset, it reports `UpdatePending=True` as well.
The reset is then rolled out on the next start.

## Troubleshooting

| Condition and reason                                          | Meaning and remedy                                                                                           |
|---------------------------------------------------------------|--------------------------------------------------------------------------------------------------------------|
| `UpgradeValid=False`, `NoUpgradePath`                         | The target version cannot be reached in one step. Upgrade to the version named in the message first.         |
| `UpgradeValid=False`, `DowngradeNotAllowed`, `InvalidVersion` | The version change is not allowed. Correct `spec.version`.                                                   |
| `UpgradeValid=False`, `InvalidUpgradeDescriptor`              | The dogu's upgrade path is broken. The dogu has to be fixed.                                                 |
| `UpgradeValid=False`, `UpgradeDescriptorUnavailable`          | The dogu registry does not provide the upgrade path. Check the registry's reachability and credentials.      |
| `Suspended=True`, `UpgradeInProgress` with `Valid=False`      | The chart of the target version is invalid. The previous version keeps running until `spec.version` is fixed. |
| `Ready=False`, `UpgradeFailed`                                | Helm could not perform the upgrade, e.g. because a hook failed. Flux retries it automatically.               |

## For dogu developers

### Upgrade path: `dogu-upgrade.yaml`

The upgrade path is a file `dogu-upgrade.yaml` in the root of the Helm chart.
On push, the dogu registry derives the upgrade path the operator checks from it; the operator additionally reads the Helm options from the chart of the target version.

```yaml
upgrades:
  - from: ">=1.0.0 <=1.7.0"
    to: "1.8.0"
  - from: ">=1.8.0 <2.0.0"
    to: "2.0.0"
    isMigration: true
    helmTimeout: 15m
```

| Field         | Meaning                                                                                                        |
|---------------|----------------------------------------------------------------------------------------------------------------|
| `from`        | Semver range of the installed versions the entry applies to. The ranges must not overlap.                      |
| `to`          | The furthest version that may be reached from this range.                                                      |
| `isMigration` | Marks an upgrade with a migration.                                                                             |
| `helmTimeout` | Timeout of the upgrade's Helm operation as Go duration, e.g. `15m`. It includes the hooks.                     |

Further fields are ignored.
An invalid `helmTimeout` holds the upgrade; the dogu reports the error in `Ready`.

### Upgrade context: `upgradeConfig`

The operator sets the value `upgradeConfig` for every dogu:

```yaml
upgradeConfig:
  isUpgrade: true   # true only during an upgrade
  from: "1.8.0"     # installed version, empty otherwise
  to: "2.0.0"       # target version, empty otherwise
```

- **Guard hooks**: After the upgrade, the operator resets `upgradeConfig`, which triggers another `helm upgrade`.
  Upgrade hooks such as `pre-upgrade` jobs therefore have to be guarded with `{{ if .Values.upgradeConfig.isUpgrade }}`, otherwise they run a second time.
- **Set defaults**: `upgradeConfig` should be part of `values.yaml` with `isUpgrade: false` and empty versions.
  The dogu registry renders the chart without the operator; without defaults, a template accessing `.Values.upgradeConfig.isUpgrade` fails.
- **Schema**: If `values.schema.json` sets `additionalProperties: false` at the root, it has to allow `upgradeConfig` like `global`, otherwise validation and upgrade fail.

A complete example with two versions and a guarded `pre-upgrade` hook is available in [`testdata/upgrade-testdogu`](../../../testdata/upgrade-testdogu).
