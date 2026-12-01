# v3-Dogus upgraden

Ein v3-Dogu wird über `spec.version` der Dogu-Ressource auf eine neue Version gehoben.
Der Dogu-Operator prüft das Upgrade, rollt es über Flux aus und reicht dem Helm-Chart des Dogus die Upgrade-Informationen weiter, damit es eigene Migrationen ausführen kann.

Die Beispiele gehen vom Namespace `ecosystem` aus und verwenden das Nexus-Dogu.

```bash
kubectl -n ecosystem patch dogus.v3beta1.k8s.cloudogu.com nexus --type=merge -p '{"spec":{"version":"2.0.0"}}'
```

## Ablauf

1. **Prüfen**: Der Operator prüft den Versionswechsel gegen den Upgrade-Pfad, den die Dogu-Registry für die Zielversion liefert.
   Das Ergebnis steht in der Condition `UpgradeValid`.
   Ein abgelehntes Upgrade ändert nichts am laufenden Dogu.
2. **Anhalten**: Vor dem Wechsel auf das neue Chart hält der Operator das HelmRelease an (`Suspended=True` mit dem Reason `UpgradeInProgress`).
   So rollt Flux das neue Chart nicht mit den bisherigen Values aus.
3. **Chart prüfen**: Das Chart der Zielversion wird geladen und gegen die Konfiguration des Dogus validiert (Condition `Valid`).
   Ist es ungültig, bleibt das HelmRelease angehalten und die bisherige Version läuft weiter.
4. **Ausrollen**: Der Operator setzt die Zielversion, die Values mit `upgradeConfig` und die Helm-Optionen des Upgrades, z. B. den Timeout, und gibt das HelmRelease frei.
   Flux führt das Upgrade aus, inklusive der Helm-Hooks des Charts.
5. **Zurücksetzen**: Sobald die Zielversion ausgerollt ist, setzt der Operator `upgradeConfig` zurück.
   Das ist ein weiteres `helm upgrade` ohne Upgrade-Kontext.

Der Fortschritt lässt sich an den Conditions und Events verfolgen:

```bash
kubectl -n ecosystem get dogus.v3beta1.k8s.cloudogu.com nexus -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.reason}{"\n"}{end}'
kubectl -n ecosystem get events --field-selector involvedObject.name=nexus
```

Das Upgrade ist abgeschlossen, wenn das Dogu wieder `Ready=True` und `Healthy=True` ist.

## Erlaubte Versionswechsel

- **Upgrade-Pfad**: Ein Upgrade darf nur einen Schritt des Upgrade-Pfads umfassen.
  Liegt die Zielversion weiter entfernt, wird das Upgrade mit `NoUpgradePath` abgelehnt; die Message nennt die Version, auf die zuerst aktualisiert werden muss.
  Ein Dogu ohne Upgrade-Pfad erlaubt jedes Upgrade.
- **Downgrades** auf eine ältere Version werden mit `DowngradeNotAllowed` abgelehnt.
- **Ungültige Versionen**, die keine semantische Version sind, werden mit `InvalidVersion` abgelehnt.
- **Dev-Charts** werden nicht gegen die Dogu-Registry geprüft (`UpgradeValid=True` mit dem Reason `UpgradeValidationSkipped`), siehe [Dev-Charts für v3-Dogus](../../development/dogu_v3_dev_charts_de.md).

Ein abgelehnter Versionswechsel wird zurückgenommen, indem `spec.version` wieder auf die installierte Version gesetzt wird.

## Gestoppte und pausierte Dogus

- **Gestoppt**: Das Upgrade wird geprüft und vorbereitet, aber erst beim nächsten Start ausgerollt.
  Bis dahin zeigt das Dogu `UpdatePending=True`.
- **Pausiert**: Während der Pause wird das Upgrade weder geprüft noch vorbereitet.
  Es wird nach dem Ende der Pause wie jede andere Änderung verarbeitet.

Wird ein Dogu gestoppt, nachdem die Zielversion ausgerollt ist, aber bevor `upgradeConfig` zurückgesetzt ist, zeigt es ebenfalls `UpdatePending=True`.
Das Zurücksetzen wird dann beim nächsten Start ausgerollt.

## Fehlerbilder

| Condition und Reason                                          | Bedeutung und Abhilfe                                                                                            |
|---------------------------------------------------------------|------------------------------------------------------------------------------------------------------------------|
| `UpgradeValid=False`, `NoUpgradePath`                         | Die Zielversion ist nicht in einem Schritt erreichbar. Zuerst auf die in der Message genannte Version upgraden.  |
| `UpgradeValid=False`, `DowngradeNotAllowed`, `InvalidVersion` | Der Versionswechsel ist nicht erlaubt. `spec.version` korrigieren.                                               |
| `UpgradeValid=False`, `InvalidUpgradeDescriptor`              | Der Upgrade-Pfad des Dogus ist fehlerhaft. Das Dogu muss korrigiert werden.                                      |
| `UpgradeValid=False`, `UpgradeDescriptorUnavailable`          | Die Dogu-Registry liefert den Upgrade-Pfad nicht. Erreichbarkeit und Zugangsdaten der Registry prüfen.           |
| `Suspended=True`, `UpgradeInProgress` mit `Valid=False`       | Das Chart der Zielversion ist ungültig. Die bisherige Version läuft weiter, bis `spec.version` korrigiert wird.   |
| `Ready=False`, `UpgradeFailed`                                | Helm konnte das Upgrade nicht ausführen, z. B. weil ein Hook fehlschlug. Flux wiederholt es automatisch.         |

## Für Dogu-Entwickler

### Upgrade-Pfad: `dogu-upgrade.yaml`

Der Upgrade-Pfad liegt als `dogu-upgrade.yaml` im Root des Helm-Charts.
Die Dogu-Registry leitet daraus beim Push den Upgrade-Pfad ab, den der Operator prüft; der Operator liest zusätzlich die Helm-Optionen aus dem Chart der Zielversion.

```yaml
upgrades:
  - from: ">=1.0.0 <=1.7.0"
    to: "1.8.0"
  - from: ">=1.8.0 <2.0.0"
    to: "2.0.0"
    isMigration: true
    helmTimeout: 15m
```

| Feld          | Bedeutung                                                                                                           |
|---------------|---------------------------------------------------------------------------------------------------------------------|
| `from`        | Semver-Bereich der installierten Versionen, für die der Eintrag gilt. Die Bereiche dürfen sich nicht überschneiden. |
| `to`          | Version, die von diesem Bereich aus höchstens erreicht werden darf.                                                 |
| `isMigration` | Markiert ein Upgrade mit Migration.                                                                                 |
| `helmTimeout` | Timeout der Helm-Operation des Upgrades als Go-Duration, z. B. `15m`. Gilt inklusive der Hooks.                     |

Weitere Felder werden ignoriert.
Ein ungültiges `helmTimeout` hält das Upgrade an; das Dogu zeigt den Fehler in `Ready`.

### Upgrade-Kontext: `upgradeConfig`

Der Operator setzt bei jedem Dogu den Value `upgradeConfig`:

```yaml
upgradeConfig:
  isUpgrade: true   # nur während eines Upgrades true
  from: "1.8.0"     # installierte Version, sonst leer
  to: "2.0.0"       # Zielversion, sonst leer
```

- **Hooks absichern**: Nach dem Upgrade setzt der Operator `upgradeConfig` zurück, was ein weiteres `helm upgrade` auslöst.
  Upgrade-Hooks wie `pre-upgrade`-Jobs müssen deshalb mit `{{ if .Values.upgradeConfig.isUpgrade }}` abgesichert sein, sonst laufen sie ein zweites Mal.
- **Defaults setzen**: `upgradeConfig` sollte mit `isUpgrade: false` und leeren Versionen in der `values.yaml` stehen.
  Die Dogu-Registry rendert das Chart ohne den Operator; ohne Defaults scheitert ein Template, das auf `.Values.upgradeConfig.isUpgrade` zugreift.
- **Schema**: Setzt `values.schema.json` auf Root-Ebene `additionalProperties: false`, muss es `upgradeConfig` wie `global` zulassen, sonst scheitern Validierung und Upgrade.

Ein vollständiges Beispiel mit zwei Versionen und einem abgesicherten `pre-upgrade`-Hook liegt unter [`testdata/upgrade-testdogu`](../../../testdata/upgrade-testdogu).
