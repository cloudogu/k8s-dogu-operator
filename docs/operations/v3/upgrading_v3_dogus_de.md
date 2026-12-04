# Ein v3-Dogu aktualisieren

Ein Upgrade eines installierten v3-Dogus wird durch das Setzen einer höheren Version in
`spec.version` in der Dogu-Ressource getriggert.

Welche Versionssprünge ein Dogu erlaubt und wie es Migrationen beim Upgrade ausführt, beschreibt für
Dogu-Entwickler die [Upgrade-API von v3-Dogus](upgrade_api_de.md).

## Upgrade durchführen

1. **Ausgangsversion prüfen.**

   Das Dogu über kubectl abfragen:
   ```bash
   kubectl -n ecosystem get dogus.v3beta1.k8s.cloudogu.com nexus
   ```

   Die Spalte `INSTALLED VERSION` zeigt die installierte Dogu-Version. Diese sollte für die spätere
   Fehlerdiagnose notiert werden. Bei einem laufenden, betriebsbereiten Dogu stimmen `SPEC VERSION`
   und `INSTALLED VERSION` überein und `READY` und `HEALTHY` stehen auf `True`. Das Upgrade sollte
   nur durchgeführt werden, wenn das Dogu ``healthy`` ist.

2. **Ausfallzeit einplanen.** 
   
   Bei einem Upgrade mit Migration fährt der Operator die alte Anwendung
   herunter. Das Dogu ist während der Migration und bis zur Betriebsbereitschaft der neuen Version
   nicht verfügbar. Das Upgrade sollte idealerweise in einem Wartungsfenster stattfinden.

3. **Zielversion setzen.**
   
   Das Upgrade kann entweder durch das Setzen der neuen Version im Blueprint oder direkt an der Dogu-Resource gesetzt werden. 
   Für ein Upgrade an der Ressource kann folgender Befehl verwendet werden:

   ```bash
   kubectl -n ecosystem patch dogus.v3beta1.k8s.cloudogu.com nexus --type=merge \
     -p '{"spec":{"version":"<zielversion>"}}'
   ```

4. **Abschluss prüfen.** 

   Das Upgrade kann mit dem folgenden Befehl beobachtet werden. 
   ```bash
   kubectl -n ecosystem get dogus.v3beta1.k8s.cloudogu.com nexus --watch
   ```
   Das Upgrade ist abgeschlossen und das Dogu betriebsbereit, sobald `INSTALLED VERSION` die angeforderte
   Zielversion zeigt und `READY` und `HEALTHY` beide auf `True` stehen. Die Beobachtung kann mit STRG+C beendet werden.



## Verlauf und Fehlerursache prüfen

Die Conditions der Dogu-Ressourcen zeigen den aktuellen Zustand des Upgrades. Während eines laufenden Upgrades kann die Condition `Ready=False` mit
dem Grund `Upgrading` erscheinen. 

```bash
kubectl -n ecosystem get dogus.v3beta1.k8s.cloudogu.com nexus \
  -o jsonpath='{range .status.conditions[*]}{.type}={.status} ({.reason}): {.message}{"\n"}{end}'
```

Weitere Meldungen aus dem Dogu-Operator werden in den Events der Dogu-Ressource angezeigt.

```bash
kubectl -n ecosystem get events \
  --field-selector involvedObject.kind=Dogu,involvedObject.name=nexus \
  --sort-by=.lastTimestamp
```

### Versionssprung abgelehnt

Hat die Condition `UpgradeValid` den Status `False` und den Grund `NoUpgradePath`, lehnt der Operator den
direkten Sprung von der installierten Version auf die Zielversion ab. Zwischen beiden liegt eine Version,
die das Dogu bei einem Upgrade nicht überspringen darf, z. B. weil dort eine Migration stattfindet.
In diesem Fall muss manuell ein Zwischenupgrade ausgeführt werden.

1. In der Message der Condition `UpgradeValid` oder im Event der Dogu-Ressource die nächste Version
   ablesen, z. B. `upgrade from 1.1.0 to 1.8.0 first`. Nennt die Message einen Bereich, z. B.
   `to a version in ~2.0 first`, eine veröffentlichte Version aus diesem Bereich wählen.
2. Diese Version als `spec.version` setzen und den Upgradeverlauf wie oben beschrieben prüfen.
3. Die ursprüngliche Zielversion erneut setzen. Empfiehlt der Operator einen weiteren
   Zwischenschritt, diesen ebenso durchführen.

### Fehlgeschlagene Upgrades beheben

<table>
<thead>
<tr><th>Status oder Reason</th><th>Bedeutung</th><th>Vorgehen</th></tr>
</thead>
<tbody>
<tr>
  <td><code>UpdatePending=True</code></td>
  <td>Die Zielversion ist vorgemerkt. Das Dogu ist gestoppt oder die Verarbeitung pausiert.</td>
  <td>Den Reason der Condition prüfen. Bei <code>Stopped</code> das Dogu zum Wartungstermin
  starten, bei <code>ReconciliationPaused</code> die Pause aufheben. Anschließend die installierte
  Version beobachten. Siehe <a href="stopping_starting_and_restarting_v3_dogus_de.md">Dogu starten
  oder Verarbeitung fortsetzen</a>.</td>
</tr>
<tr>
  <td><code>ChartNotFound</code></td>
  <td>Die Registry findet für das angeforderte Dogu keine v3-Version mit dieser Versionsnummer.</td>
  <td>Dogu-Namespace und Zielversion aus der Dogu-Ressource mit der veröffentlichten v3-Version
  vergleichen. Bei einem Schreibfehler den Eintrag korrigieren. Ist die gewünschte Version noch
  nicht verfügbar, ihre Veröffentlichung abwarten oder eine verfügbare Zielversion wählen.</td>
</tr>
<tr>
  <td><code>DownloadFailed</code></td>
  <td>Der Operator konnte das Dogu nicht aus der Registry laden.</td>
  <td>Die Meldung der Condition lesen. Bei einem Verbindungsfehler die konfigurierte
  Registry-Adresse und ihre Erreichbarkeit prüfen. Wurde das Secret <code>dogu-registry-v3</code>
  korrigiert, den Operator wie unter <a href="installing_v3_dogus_de.md#secrets">Zugang zur
  Registry</a> beschrieben neu starten.</td>
</tr>
<tr>
  <td><code>Unauthorized</code></td>
  <td>Die Registry verweigert den Zugriff auf das angeforderte Chart.</td>
  <td>Im Secret <code>ces-container-registries</code> den Eintrag für die betroffene Registry
  prüfen. Sicherstellen, dass die Zugangsdaten gültig sind und das Konto das Chart lesen darf.
  Nach der Korrektur prüfen, ob die Condition <code>ChartAvailable</code> auf <code>True</code>
  wechselt.</td>
</tr>
<tr>
  <td><code>WorkloadsNotReady</code></td>
  <td>Die Zielversion wurde ausgerollt. Mindestens ein Pod des Dogus ist noch nicht bereit.</td>
  <td>Während des Starts die Condition <code>Healthy</code> beobachten. Bleibt sie auf
  <code>False</code>, die Events der betroffenen Pods prüfen. Startet ein Container wiederholt
  neu, dessen Logs auf die Ursache des Startfehlers prüfen.</td>
</tr>
<tr>
  <td><code>UpgradeFailed</code></td>
  <td>Der letzte Upgrade-Versuch ist fehlgeschlagen. Der Operator versucht es erneut.</td>
  <td>Die Meldung der Condition und die jüngsten Dogu-Events zum selben Versuch lesen.
  Die dort genannte Ursache beheben und den nächsten automatischen Versuch beobachten.
  Den Erfolg anhand der installierten Zielversion sowie <code>Ready=True</code> und
  <code>Healthy=True</code> prüfen.</td>
</tr>
</tbody>
</table>

Zusätzlich kann die [Referenz für Conditions und Events](conditions_and_events_de.md) verwendet werden.

Bleibt nach einem Migrationsfehler unklar, welche Daten bereits migriert wurden, sollte der Support
hinzugezogen werden. Der Support benötigt folgende Informationen:

- Name und Namespace des Dogus
- Vor dem Upgrade installierte Version
- Angeforderte Zielversion
- Ausgaben der Conditions und Events der Dogu-Ressource

## Ausnahme: Upgrade-Pfadprüfung überspringen

Die Flag `spec.upgradeConfig.forceUpgrade` erlaubt auch einen sonst abgelehnten Versionssprung. Dabei können
erforderliche Migrationen ausfallen. Diese Option sollte nur verwendet werden, wenn geklärt ist, dass die gewählte
Zielversion mit dem aktuellen Datenstand betrieben werden kann. **Sie behebt keinen Migrationsfehler!**

`forceUpgrade` setzen:

```bash
kubectl -n ecosystem patch dogus.v3beta1.k8s.cloudogu.com nexus --type=merge \
  -p '{"spec":{"version":"<zielversion>","upgradeConfig":{"forceUpgrade":true}}}'
```

Den Abschluss wie oben anhand der installierten Version, `Ready` und `Healthy` prüfen. Im Anschluss sollte die Flag wieder zurückgesetzt werden:

```bash
kubectl -n ecosystem patch dogus.v3beta1.k8s.cloudogu.com nexus --type=merge \
  -p '{"spec":{"upgradeConfig":{"forceUpgrade":false}}}'
```
