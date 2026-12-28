---
title: "Quickstart"
description: "Betreiben Sie Robotelos auf Ihrem Rechner mit dem Kommandozeilentool robotelos und chatten Sie in etwa fünf Minuten mit einem Agent."
weight: 2
aliases:
  - /docs/get-started/quickstart/
---

Diese Anleitung bringt eine vollständige Robotelos-Instanz auf Ihrem Rechner zum Laufen und zeigt, wie Sie mit ihr sprechen. Sie brauchen Docker und zum Bauen aus dem Quellcode Go 1.27. Ohne Build siehe [Aus veröffentlichten Artefakten installieren](/docs/getting-started/install/) (Seite auf Englisch). Wenn Sie mit dem eingebauten Agent gesprochen haben, [erstellen Sie Ihren eigenen](/docs/getting-started/create-your-first-agent/): in der Console, mit `robotelos apply -f` oder indem Sie Claude darum bitten.

## Schritt 1: Die Tools beschaffen

Klonen Sie das Repository und bauen Sie die beiden Kommandozeilenprogramme:

```bash
git clone https://github.com/robotelos/robotelos.git robotelos
cd robotelos
go build -o robotelos ./cmd/robotelos
go build -o robotelos-chat ./cmd/robotelos-chat
```

Unter Windows heißen die Dateien `robotelos.exe` und `robotelos-chat.exe`, und Sie starten sie als `.\robotelos.exe`.

## Schritt 2: Den Rechner prüfen

```bash
./robotelos dev doctor
```

Der Befehl prüft Docker, den Konfigurationsordner und die Ports, die Robotelos verwendet. Er listet alle Probleme auf einmal auf. Schlägt etwas fehl, beheben Sie es und führen Sie den Befehl erneut aus.

## Schritt 3: Die Instanz starten

```bash
./robotelos dev up
```

Das startet eine PostgreSQL-Datenbank in Docker, wendet das Datenbank-Setup an und startet den Gateway mit einem eingebauten Mock-Agent. Außerdem startet es die Anmeldung: die Control Plane mit eigener Datenbank und einen Keycloak-Container mit einem Benutzer, `dev`. Sein Passwort steht in `~/.robotelos/dev/credentials/dev-user-password`; der Befehl gibt diesen Pfad aus, nie das Passwort, und den Befehl für die Anmeldung über die CLI. Der Benutzer `dev` verwaltet die Plattform. Keycloak wird bei jedem Start neu erstellt, melden Sie sich nach einem Neustart also erneut an. Wenn Sie nur chatten möchten, ergänzen Sie `--no-control-plane`. Lassen Sie dieses Terminal geöffnet. Der Gateway lauscht auf:

- `127.0.0.1:8787` für HTTP und WebSocket
- `127.0.0.1:8788` für gRPC

Der Befehl speichert außerdem eine Verbindung namens `dev` und macht sie zur aktuellen. Prüfen Sie sie in einem zweiten Terminal:

```bash
./robotelos context list
```

Die mit `*` markierte Zeile ist die aktuelle Instanz.

## Schritt 4: Mit dem Agent chatten

Verbinden Sie sich im zweiten Terminal mit dem Entwicklungstoken, das `dev up` gespeichert hat:

```bash
./robotelos-chat --transport sse --url http://127.0.0.1:8787
```

Der Client liest dieses Token selbst aus `~/.robotelos/dev/token`. Für ein anderes Token setzen Sie es vorher: `export ROBOTELOS_TOKEN=...` (PowerShell: `$env:ROBOTELOS_TOKEN = '...'`).

Geben Sie eine Nachricht ein, und der Mock-Agent antwortet. Geben Sie nun Folgendes ein:

```text
run ls -la
```

Der Agent bittet um Ihre Freigabe, bevor er den Befehl ausführt.

## Schritt 5: Beenden und aufräumen

Drücken Sie im ersten Terminal Strg-C, um den Gateway und die Control Plane zu beenden. Die PostgreSQL-Container und der Keycloak-Container laufen weiter, und die Datenbanken behalten ihre Daten, daher ist das nächste `dev up` schnell. So entfernen Sie diese Container:

```bash
./robotelos dev down
```

Mit `--volumes` löschen Sie zusätzlich die Daten.

## Nächste Schritte

{{< gopher pose="celebrate" >}}

- [Ersten Agent erstellen](/docs/getting-started/create-your-first-agent/) in der Console, auf der Kommandozeile oder mit Claude.
- Bringen Sie ihn mit [Agent ausliefern](/docs/operate/ship-an-agent/) in Produktion.
- Alle Befehle finden Sie in der [Referenz der Kommandozeilentools](/docs/reference/cli/).
- Hängen Sie fest? Siehe [Fehlerbehebung](/docs/troubleshooting/common-problems/).
