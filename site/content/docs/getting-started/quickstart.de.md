---
title: "Quickstart"
description: "Robotelos im Browser ansehen oder auf dem eigenen Rechner mit einem Demo-Agenten chatten."
weight: 2
aliases:
  - /docs/get-started/quickstart/
---

Sie brauchen ein laufendes Docker. Für den Chat mit dem eingebauten Demo-Agenten brauchen Sie kein Konto und keinen API-Schlüssel.

## 1. Robotelos installieren

Unter Linux und macOS brauchen Sie [Cosign](https://docs.sigstore.dev/cosign/system_config/installation/), damit das Installationsskript die veröffentlichten Pakete prüfen kann. Es installiert die CLI, den lokalen Server und das Chatprogramm gemeinsam.

```bash
curl -fsSLo install-robotelos.sh https://raw.githubusercontent.com/robotelos/robotelos/main/scripts/install.sh &&
sh install-robotelos.sh --snapshot
```

Der Installer zeigt, wie Sie den Installationsordner zu `PATH` hinzufügen, falls nötig. Unter Windows verwenden Sie die [Anleitung für fertige Downloads](/docs/getting-started/install/#part-a-run-the-binaries-on-windows) (auf Englisch) und führen die Programme als `.exe` aus.

## 2. Lokale Umgebung starten

```bash
robotelos dev up
```

Der erste Start kann ein paar Minuten dauern. Warten Sie, bis `Try it:` erscheint, und lassen Sie das Terminal offen.

Robotelos startet den Server für Unterhaltungen, den eingebauten Demo-Agenten und lokale Datenbanken. Dazu kommen die lokale Anmeldung und die Verwaltungs-API. Damit können Sie über die Kommandozeile mit Projekten, Modellen und Agenten arbeiten. Die Adressen und die Schritte zur Anmeldung stehen im Terminal. Mit `robotelos dev status` sehen Sie, welche Dienste laufen.

## 3. Hallo sagen

Öffnen Sie ein zweites Terminal und führen Sie diesen Befehl aus.

```bash
robotelos-chat
```

Tippen Sie `Hallo` und drücken Sie Enter. Der Agent antwortet mit `You said: Hallo`. Falls sich der Chat noch nicht verbinden kann, warten Sie kurz und starten Sie ihn erneut.

## 4. Robotelos beenden

Drücken Sie in beiden Terminals Strg+C. Führen Sie anschließend diesen Befehl aus. Er beendet die lokalen Dienste. Die gespeicherten Daten bleiben für den nächsten Start erhalten.

```bash
robotelos dev down
```

## Nächste Schritte

- [Erstellen Sie Ihren ersten Agenten](/docs/getting-started/create-your-first-agent/) für eine eigene Aufgabe. Die Anleitung zeigt, wie Sie ein Modell hinzufügen und dem Agenten Anweisungen geben.
- [Sehen Sie sich die Console im Browser an](/tour/#tour-console), ohne etwas zu installieren.
- [Prüfen Sie die Voraussetzungen](/docs/getting-started/requirements/) oder schauen Sie bei [häufigen Problemen](/docs/troubleshooting/common-problems/) nach.
