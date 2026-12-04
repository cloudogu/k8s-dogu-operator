# Upgrading a v3 dogu

To upgrade an installed v3 dogu, set `spec.version` in the dogu resource to a higher version.

Which version changes a dogu allows and how it migrates its data during an upgrade is described
for dogu developers in [Upgrade API of v3 dogus](upgrade_api_en.md).

## Perform the upgrade

1. **Check the installed version.** Use kubectl to inspect the dogu:

   ```bash
   kubectl -n ecosystem get dogus.v3beta1.k8s.cloudogu.com nexus
   ```

   Record the value in `INSTALLED VERSION` in case you need to troubleshoot the upgrade.
   Before you start, check that `SPEC VERSION` matches `INSTALLED VERSION` and that both
   `READY` and `HEALTHY` are `True`. Only proceed when the dogu is healthy.

2. **Plan for downtime.** If the upgrade includes a migration, the operator shuts down the old
   application. The dogu is unavailable from the start of the migration until the new version is
   ready. Schedule the upgrade during a maintenance window if possible.

3. **Set the target version.** You can set the new version in the blueprint or directly on the dogu
   resource. To update the resource directly, replace `<target-version>` with the desired version
   and run:

   ```bash
   kubectl -n ecosystem patch dogus.v3beta1.k8s.cloudogu.com nexus --type=merge \
     -p '{"spec":{"version":"<target-version>"}}'
   ```

4. **Verify completion.** Watch the dogu resource as the upgrade progresses:

   ```bash
   kubectl -n ecosystem get dogus.v3beta1.k8s.cloudogu.com nexus --watch
   ```

   The upgrade is complete and the dogu is ready for use when `INSTALLED VERSION` matches the
   target version and both `READY` and `HEALTHY` are `True`. Press Ctrl+C to stop watching.

## Monitor progress and diagnose problems

The conditions on the dogu resource show the current upgrade status. While the upgrade is in
progress, the `Ready` condition may be `False` with the reason `Upgrading`.

```bash
kubectl -n ecosystem get dogus.v3beta1.k8s.cloudogu.com nexus \
  -o jsonpath='{range .status.conditions[*]}{.type}={.status} ({.reason}): {.message}{"\n"}{end}'
```

Check the events on the dogu resource for additional messages from the operator:

```bash
kubectl -n ecosystem get events \
  --field-selector involvedObject.kind=Dogu,involvedObject.name=nexus \
  --sort-by=.lastTimestamp
```

### Rejected upgrade path

If the `UpgradeValid` condition is `False` with the reason `NoUpgradePath`, the operator has rejected
the direct upgrade from the installed version to the target version. A version lies between them that
the dogu must not skip during an upgrade, for example because its data is migrated there. To upgrade
through the required intermediate version:

1. Read the next version from the message of the `UpgradeValid` condition or the event on the dogu
   resource, e.g. `upgrade from 1.1.0 to 1.8.0 first`. If the message names a range, e.g.
   `to a version in ~2.0 first`, choose a published version from that range.
2. Set `spec.version` to that version and verify that the upgrade completes as described above.
3. Set `spec.version` to the original target version again. If the operator recommends another
   intermediate version, repeat these steps.

### Troubleshoot failed upgrades

<table>
<thead>
<tr><th>Status or reason</th><th>Meaning</th><th>Action</th></tr>
</thead>
<tbody>
<tr>
  <td><code>UpdatePending=True</code></td>
  <td>The target version is pending because the dogu is stopped or reconciliation is paused.</td>
  <td>Check the condition reason. For <code>Stopped</code>, start the dogu during the maintenance
  window. For <code>ReconciliationPaused</code>, resume reconciliation. Then watch the installed
  version. See <a href="stopping_starting_and_restarting_v3_dogus_en.md">Starting a dogu or
  resuming reconciliation</a>.</td>
</tr>
<tr>
  <td><code>ChartNotFound</code></td>
  <td>The registry could not find a v3 release of this dogu with the requested version number.</td>
  <td>Compare the dogu namespace and target version in the dogu resource with the published v3
  release. Correct any typos. If the requested version is not yet available, wait for its release
  or choose an available target version.</td>
</tr>
<tr>
  <td><code>DownloadFailed</code></td>
  <td>The operator could not download the dogu from the registry.</td>
  <td>Read the condition message. For a connection error, check the configured registry address
  and whether it is reachable. If you corrected the <code>dogu-registry-v3</code> secret,
  restart the operator as described in <a href="installing_v3_dogus_en.md#secrets">Secrets</a>.</td>
</tr>
<tr>
  <td><code>Unauthorized</code></td>
  <td>The registry denied access to the requested chart.</td>
  <td>Check the registry entry in the <code>ces-container-registries</code> secret. Verify that
  the credentials are valid and that the account has permission to read the chart. After correcting
  the entry, check that the <code>ChartAvailable</code> condition changes to <code>True</code>.</td>
</tr>
<tr>
  <td><code>WorkloadsNotReady</code></td>
  <td>The target version has been rolled out, but at least one dogu pod is still starting or
  is otherwise unready.</td>
  <td>Watch the <code>Healthy</code> condition during startup. If it stays <code>False</code>,
  check the events for the affected pods. If a container keeps restarting, check its logs for the
  cause of the startup failure.</td>
</tr>
<tr>
  <td><code>UpgradeFailed</code></td>
  <td>The last upgrade attempt failed. The operator will retry automatically.</td>
  <td>Read the condition message and recent dogu events for that attempt. Address the reported
  cause and monitor the next attempt. Verify that the installed version matches the target version
  and that both <code>Ready</code> and <code>Healthy</code> are <code>True</code>.</td>
</tr>
</tbody>
</table>

For more information, see the [conditions and events reference](conditions_and_events_en.md).

If a migration fails and you cannot tell which data has already been migrated, contact support.
Provide the following information:

- Dogu name and namespace
- Version installed before the upgrade
- Requested target version
- Output of the conditions and events commands for the dogu resource

## Bypass the upgrade path check

Setting `spec.upgradeConfig.forceUpgrade` allows a version change that the operator would otherwise
reject. This can skip required migrations. Use this option only after confirming that the target
version can run with the data in its current state. **It cannot fix a failed migration.**

Set the target version and enable `forceUpgrade` together:

```bash
kubectl -n ecosystem patch dogus.v3beta1.k8s.cloudogu.com nexus --type=merge \
  -p '{"spec":{"version":"<target-version>","upgradeConfig":{"forceUpgrade":true}}}'
```

Verify the installed version and the `Ready` and `Healthy` conditions as described above.
After the upgrade completes, disable `forceUpgrade`:

```bash
kubectl -n ecosystem patch dogus.v3beta1.k8s.cloudogu.com nexus --type=merge \
  -p '{"spec":{"upgradeConfig":{"forceUpgrade":false}}}'
```
