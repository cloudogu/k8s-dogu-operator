# Upgrade API of v3 dogus

This page is meant for dogu developers.
With the upgrade API, a dogu defines which versions an upgrade must not skip and what the dogu operator should do when an upgrade reaches them.
How an administrator performs an upgrade is described in [Upgrading a v3 dogu](upgrading_v3_dogus_en.md).

## Principle

The **upgrade path** of a dogu consists of **mandatory upgrades** only.
A mandatory upgrade defines a version or version range an upgrade must not skip, for example because the data is migrated there.
Every upgrade no mandatory upgrade is due for is a **simple upgrade** and allowed without restriction.
Minor and patch upgrades therefore need no entry of their own.

- A chart without `dogu-upgrade.yaml` or with an empty list allows every upgrade.
- The operator refuses downgrades regardless of the upgrade path.
- The operator checks an upgrade against the upgrade path of the **target version**.
  The dogu registry derives it from the chart on push, so the operator does not need to load the chart for this.
  The upgrade path of a new version therefore has to contain all mandatory upgrades before it.

## File `dogu-upgrade.yaml`

The upgrade path is a file `dogu-upgrade.yaml` in the root of the Helm chart:

```yaml
upgrades:
  - from: "<1.8.0"
    to: "1.8.0"
  - from: ">=1.8.0 <2.0.0"
    to: "~2.0"
    isMigration: true
    helmTimeout: 15m
    scaleSelectors:
      - matchLabels:
          dogu.name: nexus
```

| Field            | Meaning                                                                                                                                      |
|------------------|----------------------------------------------------------------------------------------------------------------------------------------------|
| `from`           | Semver range of the installed versions the mandatory upgrade applies to.                                                                     |
| `to`             | Version or semver range that may be reached at most from `from`, e.g. `2.0.0`, or `~2.0` for all 2.0 patch versions.                        |
| `isMigration`    | The chart starts an upgrade migration during the mandatory upgrade, e.g. a job via a Helm hook. See [Helm value `upgrade`](#helm-value-upgrade). |
| `helmTimeout`    | Timeout of the upgrade's Helm operation as Go duration, e.g. `15m`. It includes the hooks.                                                   |
| `scaleSelectors` | Label selectors of the Deployments and StatefulSets the operator scales to zero replicas before the upgrade. DaemonSets are not scaled.       |

Further fields are ignored.
The ranges follow the syntax of [Masterminds/semver](https://github.com/Masterminds/semver#checking-version-constraints), e.g. `<2.0.0`, `>=1.8.0 <2.0.0`, `~2.0` or `^2`.
Pre-release versions such as `1.9.0-rc.1` count like any other version and lie in `<2.0.0`, for example.

## When a mandatory upgrade is due

A mandatory upgrade is due if the installed version lies in `from` and the target version does not.
Then the target version has to lie in `to`, otherwise the operator refuses the upgrade.
If the installed and the target version lie in the same `from` range, or the installed version lies in no `from` range, it is a simple upgrade.

With the example above:

| Upgrade       | Result                                                             |
|---------------|--------------------------------------------------------------------|
| 1.1.0 → 1.5.0 | simple upgrade                                                     |
| 1.1.0 → 1.8.0 | first mandatory upgrade                                            |
| 1.1.0 → 1.9.0 | refused, upgrade to 1.8.0 first                                    |
| 1.1.0 → 2.0.1 | refused, upgrade to 1.8.0 first                                    |
| 1.9.0 → 2.0.1 | second mandatory upgrade, with upgrade migration and its options   |
| 1.9.0 → 2.1.0 | refused, upgrade to a version in `~2.0` first                      |
| 2.0.0 → 2.0.1 | simple upgrade                                                     |
| 2.0.1 → 2.1.0 | simple upgrade                                                     |

The operator reports a refused upgrade with `UpgradeValid=False` and the reason `NoUpgradePath`.
The message names the version to upgrade to first, e.g. `upgrade from 1.1.0 to 1.8.0 first` or `upgrade from 1.9.0 to a version in ~2.0 first`.
It reports overlapping `from` ranges or invalid ranges with the reason `InvalidUpgradeDescriptor`.

### Rules for the upgrade path

- **Leave the first entry open downwards**: The `from` range of the first mandatory upgrade should have no lower bound, e.g. `<1.8.0` instead of `>=1.0.0 <1.8.0`.
  Otherwise, an upgrade from an older version is a simple upgrade and skips all mandatory upgrades.
- **Keep `to` before the next mandatory upgrade**: The `to` range of a mandatory upgrade must not reach beyond the `from` of the next mandatory upgrade.
  For example, `to: ">=1.8.0"` before a mandatory upgrade `from: ">=1.8.0 <2.0.0"` would allow an upgrade from 1.5.0 directly to 2.5.0.
  The operator does not detect this.
- **Do not overlap `from` ranges**: Every installed version may lie in at most one `from` range.

## What happens during a mandatory upgrade

If a mandatory upgrade is due, the operator performs the upgrade as follows:

1. It scales the workloads selected by `scaleSelectors` to zero replicas and waits until they are shut down.
2. It sets the target version and the value `upgrade` and rolls out the upgrade via Flux with the `helmTimeout` of the mandatory upgrade.
3. Once the target version is rolled out, it resets the value `upgrade`.
   This is another `helm upgrade`, only after an upgrade migration.

For a simple upgrade, none of this happens: the operator rolls out the target version like any other change, without scaling, without `helmTimeout` and without upgrade migration.

## Helm value `upgrade`

The operator sets the value `upgrade` for every dogu:

```yaml
upgrade:
  isMigration: true   # only during a mandatory upgrade with isMigration: true
  from: "1.9.0"       # installed version, empty otherwise
  to: "2.0.1"         # target version, empty otherwise
```

For a simple upgrade, a mandatory upgrade without `isMigration` and without upgrade, `isMigration` is `false` and the versions are empty.
The operator overrides an own value `upgrade` of the dogu from `spec.values`.
The value is not related to `spec.upgradeConfig` of the dogu resource.

- **Guard hooks**: Upgrade migrations such as `pre-upgrade` jobs have to be guarded with `isMigration`, otherwise they run on every simple upgrade and once more on the reset after the upgrade:

  ```yaml
  {{- if .Values.upgrade.isMigration }}
  apiVersion: batch/v1
  kind: Job
  metadata:
    name: {{ .Release.Name }}-pre-upgrade
    annotations:
      helm.sh/hook: pre-upgrade
  # ...
  {{- end }}
  ```

- **Set defaults**: `upgrade` should be part of `values.yaml` with `isMigration: false` and empty versions.
  The dogu registry renders the chart without the operator; without defaults, a template accessing `.Values.upgrade.isMigration` fails.
- **Schema**: If `values.schema.json` sets `additionalProperties: false` at the root, it has to allow `upgrade` like `global`, otherwise validation and upgrade fail.

## Example

The upgrade test dogu in `testdata/upgrade-testdogu` of the [k8s-dogu-operator repository](https://github.com/cloudogu/k8s-dogu-operator) shows the upgrade API in several versions:

| Version | Shows                                                                                                                                                          |
|---------|----------------------------------------------------------------------------------------------------------------------------------------------------------------|
| 1.0.0   | Initial version without mandatory upgrade.                                                                                                                     |
| 2.0.0   | Mandatory upgrade with upgrade migration in a guarded `pre-upgrade` hook.                                                                                      |
| 3.0.0   | Two mandatory upgrades; 1.0.0 → 3.0.0 is refused. `upgradeTest` in `spec.values` lets the hook fail or exceed the timeout.                                    |
| 3.0.1   | First mandatory upgrade open downwards, second with `to: "~3.0"` and `scaleSelectors`; 2.0.0 → 3.0.1 is a mandatory upgrade, 3.0.0 → 3.0.1 a simple upgrade. |
