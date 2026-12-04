# Upgrade-API von v3-Dogus

Diese Seite richtet sich an Dogu-Entwickler.
Mit der Upgrade-API legt ein Dogu fest, welche Versionen bei einem Upgrade nicht übersprungen werden dürfen und was der Dogu-Operator beim Erreichen dieser Versionen tun soll.
Wie ein Administrator ein Upgrade durchführt, beschreibt [Ein v3-Dogu aktualisieren](upgrading_v3_dogus_de.md).

## Grundprinzip

Der **Upgrade-Pfad** eines Dogus besteht nur aus **Pflichtupgrades**.
Ein Pflichtupgrade legt fest, dass ein Upgrade eine Version oder einen Versionsbereich nicht überspringen darf, z. B. weil dort eine Migration der Daten stattfindet.
Jedes Upgrade, bei dem kein Pflichtupgrade fällig ist, ist ein **einfaches Upgrade** und ohne Einschränkung erlaubt.
Minor- und Patch-Upgrades brauchen deshalb keinen eigenen Eintrag.

- Ein Chart ohne `dogu-upgrade.yaml` oder mit leerer Liste erlaubt jedes Upgrade.
- Downgrades lehnt der Operator unabhängig vom Upgrade-Pfad ab.
- Der Operator prüft ein Upgrade gegen den Upgrade-Pfad der **Zielversion**.
  Die Dogu-Registry leitet ihn beim Push aus dem Chart ab, sodass der Operator das Chart dafür nicht laden muss.
  Der Upgrade-Pfad einer neuen Version muss deshalb alle Pflichtupgrades enthalten, die vor ihr liegen.

## Datei `dogu-upgrade.yaml`

Der Upgrade-Pfad liegt als `dogu-upgrade.yaml` im Root des Helm-Charts:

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

| Feld             | Bedeutung                                                                                                                                         |
|------------------|---------------------------------------------------------------------------------------------------------------------------------------------------|
| `from`           | Semver-Bereich der installierten Versionen, für die das Pflichtupgrade gilt.                                                                      |
| `to`             | Version oder Semver-Bereich, auf den von `from` aus höchstens upgegradet werden darf, z. B. `2.0.0` oder `~2.0` für alle 2.0-Patch-Versionen.     |
| `isMigration`    | Das Chart startet beim Pflichtupgrade eine Upgrade-Migration, z. B. einen Job über einen Helm-Hook. Siehe [Helm-Value `upgrade`](#helm-value-upgrade). |
| `helmTimeout`    | Timeout der Helm-Operation des Upgrades als Go-Duration, z. B. `15m`. Er gilt inklusive der Hooks.                                                |
| `scaleSelectors` | Label-Selektoren der Deployments und StatefulSets, die der Operator vor dem Upgrade auf null Replicas skaliert. DaemonSets werden nicht skaliert. |

Weitere Felder werden ignoriert.
Die Bereiche folgen der Syntax von [Masterminds/semver](https://github.com/Masterminds/semver#checking-version-constraints), z. B. `<2.0.0`, `>=1.8.0 <2.0.0`, `~2.0` oder `^2`.
Vorabversionen wie `1.9.0-rc.1` zählen wie jede andere Version und liegen z. B. in `<2.0.0`.

## Wann ein Pflichtupgrade fällig ist

Ein Pflichtupgrade ist fällig, wenn die installierte Version in `from` liegt und die Zielversion nicht.
Dann muss die Zielversion in `to` liegen, sonst lehnt der Operator das Upgrade ab.
Liegen installierte Version und Zielversion im selben `from`-Bereich oder liegt die installierte Version in keinem `from`-Bereich, ist es ein einfaches Upgrade.

Mit dem Beispiel oben:

| Upgrade       | Ergebnis                                                                        |
|---------------|---------------------------------------------------------------------------------|
| 1.1.0 → 1.5.0 | einfaches Upgrade                                                               |
| 1.1.0 → 1.8.0 | erstes Pflichtupgrade                                                           |
| 1.1.0 → 1.9.0 | abgelehnt, zuerst auf 1.8.0 upgraden                                            |
| 1.1.0 → 2.0.1 | abgelehnt, zuerst auf 1.8.0 upgraden                                            |
| 1.9.0 → 2.0.1 | zweites Pflichtupgrade, mit Upgrade-Migration und seinen Optionen               |
| 1.9.0 → 2.1.0 | abgelehnt, zuerst auf eine Version aus `~2.0` upgraden                          |
| 2.0.0 → 2.0.1 | einfaches Upgrade                                                               |
| 2.0.1 → 2.1.0 | einfaches Upgrade                                                               |

Ein abgelehntes Upgrade meldet der Operator mit `UpgradeValid=False` und dem Reason `NoUpgradePath`.
Die Message nennt die Version, auf die zuerst upgegradet werden muss, z. B. `upgrade from 1.1.0 to 1.8.0 first` oder `upgrade from 1.9.0 to a version in ~2.0 first`.
Sich überschneidende `from`-Bereiche oder ungültige Bereiche meldet er mit dem Reason `InvalidUpgradeDescriptor`.

### Regeln für den Upgrade-Pfad

- **Ersten Eintrag nach unten offen lassen**: Der `from`-Bereich des ersten Pflichtupgrades sollte keine untere Grenze haben, z. B. `<1.8.0` statt `>=1.0.0 <1.8.0`.
  Sonst ist ein Upgrade von einer älteren Version ein einfaches Upgrade und überspringt alle Pflichtupgrades.
- **`to` nicht über das nächste Pflichtupgrade hinaus**: Der `to`-Bereich eines Pflichtupgrades darf nicht in den Bereich hinter dem `from` des nächsten Pflichtupgrades reichen.
  Ein `to: ">=1.8.0"` vor einem Pflichtupgrade `from: ">=1.8.0 <2.0.0"` würde z. B. ein Upgrade von 1.5.0 direkt auf 2.5.0 erlauben.
  Der Operator erkennt das nicht.
- **`from`-Bereiche nicht überschneiden**: Jede installierte Version darf in höchstens einem `from`-Bereich liegen.

## Was bei einem Pflichtupgrade passiert

Ist ein Pflichtupgrade fällig, führt der Operator das Upgrade so aus:

1. Er skaliert die Workloads, die `scaleSelectors` auswählt, auf null Replicas und wartet, bis sie heruntergefahren sind.
2. Er setzt die Zielversion und den Value `upgrade` und rollt das Upgrade mit dem `helmTimeout` des Pflichtupgrades über Flux aus.
3. Sobald die Zielversion ausgerollt ist, setzt er den Value `upgrade` zurück.
   Das ist ein weiteres `helm upgrade`, nur nach einer Upgrade-Migration.

Bei einem einfachen Upgrade entfällt all das: Der Operator rollt die Zielversion wie jede andere Änderung aus, ohne Skalierung, ohne `helmTimeout` und ohne Upgrade-Migration.

## Helm-Value `upgrade`

Der Operator setzt bei jedem Dogu den Value `upgrade`:

```yaml
upgrade:
  isMigration: true   
  from: "1.9.0"       # installierte Version, sonst leer
  to: "2.0.1"         # Zielversion, sonst leer
```

Bei einem einfachen Upgrade, einem Pflichtupgrade ohne `isMigration` und ohne Upgrade ist `isMigration` `false` und die Versionen sind leer.
Der Operator überschreibt einen eigenen Value `upgrade` des Dogus aus `spec.values`.

- **Hooks absichern**: Upgrade-Migrationen wie `pre-upgrade`-Jobs müssen mit `isMigration` abgesichert sein, sonst laufen sie bei jedem einfachen Upgrade und beim Zurücksetzen nach dem Upgrade ein weiteres Mal:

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

- **Defaults setzen**: `upgrade` sollte mit `isMigration: false` und leeren Versionen in der `values.yaml` stehen.
  Die Dogu-Registry rendert das Chart ohne den Operator; ohne Defaults scheitert ein Template, das auf `.Values.upgrade.isMigration` zugreift.
- **Schema**: Setzt `values.schema.json` auf Root-Ebene `additionalProperties: false`, muss es `upgrade` wie `global` zulassen, sonst scheitern Validierung und Upgrade.

## Beispiel

Das Upgrade-Testdogu in `testdata/upgrade-testdogu` des [k8s-dogu-operator-Repositorys](https://github.com/cloudogu/k8s-dogu-operator) zeigt die Upgrade-API in mehreren Versionen:

| Version | Zeigt                                                                                                                                                    |
|---------|----------------------------------------------------------------------------------------------------------------------------------------------------------|
| 1.0.0   | Ausgangsversion ohne Pflichtupgrade.                                                                                                                     |
| 2.0.0   | Pflichtupgrade mit Upgrade-Migration in einem abgesicherten `pre-upgrade`-Hook.                                                                          |
| 3.0.0   | Zwei Pflichtupgrades; 1.0.0 → 3.0.0 wird abgelehnt. Über `upgradeTest` in `spec.values` lassen sich ein fehlschlagender oder zu langsamer Hook auslösen. |
| 3.0.1   | Erstes Pflichtupgrade nach unten offen, zweites mit `to: "~3.0"` und `scaleSelectors`; 2.0.0 → 3.0.1 ist ein Pflichtupgrade, 3.0.0 → 3.0.1 ein einfaches Upgrade. |
