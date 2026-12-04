# Debugging von V3-Dogus

Wenn ein Dogu nicht ordnungsgemäß läuft, muss möglicherweise innerhalb des Clusters eine Fehlersuche durchgeführt werden, indem über `kubectl` eine Verbindung zu den entsprechenden Pods hergestellt wird. In vielen Fällen sind die Vorgehensweisen bei V2- und V3-Dogus identisch, es gibt jedoch auch Unterschiede.
Während V2-Dogus in ihrem Dogu-CR ein [`supportMode`](../dogu_support_mode_de.md)-Flag hatten, ist dies bei V3-Dogus nicht mehr der Fall. Mit dem Kommando [`kubectl debug`](https://kubernetes.io/docs/reference/kubectl/generated/kubectl_debug/) können jedoch sehr ähnliche Ergebnisse erzielt werden.

## Verbindung zu einem laufenden Pod herstellen

Im einfachsten Fall lässt sich schlicht eine Shell auf dem relevanten Pod des Dogus öffnen:

```bash
kubectl exec -it <Pod-Name> -- /bin/sh
```
Dies funktioniert nur, wenn der Pod gestartet werden kann und weiterhin läuft und wenn er ein Tool wie `sh` enthält, das dafür genutzt werden kann. Distroless-Container z.B. stellen keine Tools zur Verfügung, die zum Debuggen verwendet werden könnten.

Wenn es sich nicht um den Hauptcontainer des gewünschten Pods handelt, kann stattdessen die Option `--container` verwendet werden, um eine Verbindung zu einem Sidecar- oder einem "hängenden" Init-Container herzustellen:

```bash
kubectl exec -it <Pod-Name> --container <Container-Name> -- /bin/sh
```

Bei distroless Containern hilft das nicht weiter, hier kann stattdessen dem Pod ein Debug-Container hinzugefügt werden.

## Hinzufügen eines Containers zu einem Pod

Mit `kubectl debug` kann einem bestehenden Pod auch ein Debug-Container (_ephemeral container_) mit einem beliebigen Image hinzugefügt werden:

```bash
kubectl debug <Pod-Name> -it --image=alpine --target=<Container-Name> --profile=general
```
Damit öffnet sich eine Shell, in der die laufenden Prozesse des Zielcontainers mit Befehlen wie `ps` oder `top` untersucht werden können und über `/proc/<pid>/root/` Zugriff auf das Dateisystem des Zielcontainers besteht (wobei `<pid>` die Prozess-ID des Root-Prozesses des Zielcontainers ist, in der Regel einfach `1`).

Falls der zu untersuchende Container als Nicht-Root-Benutzer ausgeführt wird, ist möglicherweise ein Image erforderlich, das unter demselben Benutzer läuft, oder alternativ ein benutzerdefiniertes Profil mit der Option `--custom`.

## Eine Kopie eines Pods untersuchen
Bei Fehlern beim Start kann es vorkommen, dass der Pod in einer Neustartschleife hängen bleibt – genau dafür war der alte `supportMode` gedacht. Um einen ähnlichen Effekt zu erzielen, kann mithilfe der Option `--copy-to` von `kubectl debug` eine (modifizierte) Kopie des Pods erstellt werden, um diesen zu untersuchen, und den Startbefehl durch einen beliebigen anderen zu ersetzen.

So kann z. B. eine Kopie des Nexus-Pods gestartet werden, indem der Start der Nexus-Anwendung durch die Ausführung einer Shell ersetzt wird, sodass das Dateisystem innerhalb der Pod-Kopie direkt untersucht werden kann:

```bash
kubectl debug <nexus-pod-name> --copy-to nexus-debug  -it --container=nexus --keep-labels --same-node --profile=general -- sh
```
> [!Tip]
> Die Option `--keep-labels` kopiert auch die Labels des ursprünglichen Pods, die im Fall von Nexus erforderlich sind, damit der Pod mit der Datenbank kommunizieren kann. Da der Init-Container von Nexus versucht, eine Verbindung zur Datenbank herzustellen, wird der Hauptcontainer von Nexus niemals gestartet, wenn die Datenbank nicht erreichbar ist.
>
> Die Option `--same-node` ist notwendig, wenn der Pod ein PVC im ReadWriteOnce (RWO) Modus einbindet, um sicherzustellen, dass die Pod-Kopie den gleichen PVC mounten kann, was nur möglich ist, wenn die Pod-Kopie auf demselben Knoten wie der ursprüngliche Pod ausgeführt wird.

## Aufräumen

Am Ende müssen alle über `kubectl debug --copy-to` erstellten Pods manuell bereinigt werden, nachdem die Fehlersuche abgeschlossen ist. Zu einem Pod hinzugefügte _ephemeral containers_ können nicht direkt gelöscht werden, verschwinden jedoch nach einem Neustart des Pods.

## Berechtigungen
Für all dies sind Berechtigungen zum Erstellen, Aktualisieren/Patchen und Löschen (zum Aufräumen) von Pods und/oder _ephemeral containers_ erforderlich. Je nach Vorgehen werden also nicht nur Änderungsberechtigungen für `pods`, sondern auch für die Unterressourcen `pods/exec` bzw. `pods/ephemeralcontainers` benötigt.

>[!Warning]
> Die erforderlichen Berechtigungen bieten auch die Möglichkeit, auf alle Daten in den Pods zuzugreifen, einschließlich aller eingebundenen Secrets.

## Referenzen
- [supportMode für V2 dogus](../dogu_support_mode_de.md)
- [kubectl exec](https://kubernetes.io/docs/reference/kubectl/generated/kubectl_exec/)
- [kubectl debug](https://kubernetes.io/docs/reference/kubectl/generated/kubectl_debug/)
- [Laufende Pods debuggen](https://kubernetes.io/docs/tasks/debug/debug-application/debug-running-pod/)