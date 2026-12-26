---
title: "Anforderungen und Support"
description: "Was Sie zum Betrieb von Robotelos brauchen und was auf welcher Plattform getestet wurde."
weight: 1
---

Lesen Sie diese Seite vor dem [Quickstart](/docs/getting-started/quickstart/). Sie listet auf, was jede Art der Nutzung von Robotelos braucht, und sagt klar, was das Projekt testet und was nicht.

## Was Sie brauchen

| Wenn Sie das tun wollen | Sie brauchen |
|---|---|
| Die lokale Instanz mit `robotelos dev` betreiben | Eine laufende Docker-Engine, und Go 1.27 beim Bauen aus dem Quellcode. `robotelos dev doctor` prüft den Rechner. Veröffentlichte Binärdateien: [Aus veröffentlichten Artefakten installieren](/docs/getting-started/install/) (Seite auf Englisch) |
| Aus dem Quellcode bauen | Die in `go.mod` festgelegte Go-Toolchain, derzeit `go1.27.5`. Go 1.21 oder neuer lädt die festgelegte Toolchain selbst herunter, solange `GOTOOLCHAIN` auf dem Standardwert steht |
| Den Gateway selbst betreiben | PostgreSQL, zwei Datenbankrollen (eine Anwendungsrolle und eine Worker-Rolle) und eine Token-Datei. Siehe [Den Gateway betreiben](/docs/deploy/run-the-gateway/) |
| Auf Kubernetes installieren | Docker, `kind`, `kubectl` und `helm` für den geführten Test mit zwei Clustern; einen Kubernetes-Cluster, einen OIDC-Provider und PostgreSQL für Ihre eigene Installation. Siehe [Fleets](/docs/concepts/fleets/) |
| An der Console oder der Dokumentation arbeiten | Node.js sowie Hugo mit Dart Sass für diese Website. Siehe [Mitwirken](/docs/project/contributing/) |

## Ports

Die lokale Instanz und ein Gateway verwenden standardmäßig diese Ports:

| Port | Verwendung |
|---|---|
| `8787` | HTTP: Server-Sent Events, WebSocket, `/healthz` und `/readyz` |
| `8788` | gRPC (mit `ROBOTELOS_GATEWAY_GRPC_ADDR=off` deaktivieren) |

## Was getestet wird

| Bereich | Getestet mit | Hinweise |
|---|---|---|
| Build, Unit- und Integrationstests | Linux (Ubuntu) in der CI, Go 1.27.5 | Das einzige Betriebssystem in der CI-Matrix |
| macOS und Windows | Von Maintainern genutzt, nicht in der CI | Der Quickstart nennt die Windows-Befehle. Betrachten Sie einen Fehler dort als Bug und melden Sie ihn |
| PostgreSQL | 17.6 in den Integrationstests; 16 im Container von `robotelos dev` | Der Gateway braucht Row Level Security und prüft sie beim Start |
| Kubernetes | `kind`-Cluster in den Installations- und Ausfalltests | Eine Support-Matrix der Kubernetes-Versionen gibt es noch nicht |
| Agent-Substrate-Hosting | Auf einem Live-Cluster nicht verifiziert | Behandeln Sie es als experimentell |

Steht Ihre Plattform nicht in dieser Tabelle, funktioniert sie womöglich trotzdem, aber niemand hat es geprüft.

## Nächste Schritte

- [Quickstart](/docs/getting-started/quickstart/)
- [Hinweise für den Produktivbetrieb](/docs/getting-started/production-notes/), bevor Sie eine Instanz anderen zugänglich machen
- [Fehlerbehebung](/docs/troubleshooting/common-problems/), wenn `robotelos dev doctor` ein Problem meldet
