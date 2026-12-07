---
title: "Hinweise für den Produktivbetrieb"
description: "Eine Checkliste, die Sie abarbeiten sollten, bevor Sie einen Gateway oder eine Control Plane anderen zugänglich machen, samt dem, was noch nicht bereit ist."
weight: 5
---

Der Quickstart bringt eine Instanz auf Ihrem Rechner zum Laufen. Bevor sich andere auf eine verlassen, arbeiten Sie diese Liste durch. Jeder Punkt sagt, warum er wichtig ist und wo die Details stehen.

> **Vorabversion.** Robotelos ist noch kein fertiges Produkt. Diese Seite listet auf, was zu konfigurieren ist und was noch experimentell ist. Sie ist kein Versprechen, dass eine Installation für kritische Workloads bereit ist.

## Datenbank

- **Verwenden Sie PostgreSQL 17**, die Version, gegen die die Integrationstests laufen. Der Container von `robotelos dev` nutzt 16 und ist für die Entwicklung gedacht.
- **Migrieren Sie als Datenbankeigentümer**, nicht mit den Rollen des Gateways. Siehe [Datenbankmigrationen](/docs/deploy/database-migrations/).
- **Vergeben Sie für die beiden Rollen echte Passwörter.** Die Migrationen legen `robotelos_app` und `robotelos_worker` ohne Passwort an.
- **Lassen Sie `ROBOTELOS_GATEWAY_ALLOW_UNSAFE_DATABASE_ROLE` auf `false`.** Der Gateway startet nicht, wenn seine Anwendungsrolle Row Level Security umgehen kann, und genau diese Prüfung hält Accounts getrennt.
- **Bearbeiten Sie nie eine angewendete Migration.** Das Tool meldet sie als geändert und bricht ab.

## Zugriff

- **Setzen Sie TLS vor jede Bindung.** Das Protokoll verschlüsselt nicht, und das Bearer-Token wäre sonst im Netz lesbar. Verwenden Sie `https://` und `wss://` in Discovery-Dokumenten. Siehe [Sicherheit](/docs/operate/security/).
- **Verwenden Sie lange zufällige Tokens**, schreibgeschützt eingehängt und außerhalb der Versionsverwaltung. Die statische Token-Datei eignet sich für Entwicklung und kleine Installationen.
- **Setzen Sie `ROBOTELOS_GATEWAY_ALLOWED_ORIGINS`** auf die Origins Ihrer Web-Apps. Bleibt der Wert leer, sind WebSocket-Verbindungen von Browsern anderer Origins nicht erlaubt.
- **Lassen Sie die Limits aktiv.** Verbindungen, Subscriptions und Befehle pro Principal haben Standardwerte. Ändern Sie sie über die [Gateway-Konfiguration](/docs/reference/gateway-configuration/), statt sie zu entfernen.

## Betrieb

- **Betreiben Sie mehr als ein Replikat.** Replikate teilen sich die Datenbank und übernehmen Agent-Turns über ein Lease (`ROBOTELOS_GATEWAY_TURN_LEASE`, standardmäßig 30 Sekunden). Ein Turn, der dreimal fehlschlägt, endet als fehlgeschlagen.
- **Prüfen Sie `/healthz` und `/readyz`** von Ihrem Load Balancer oder Orchestrator aus.
- **Senden Sie Telemetrie an einen Collector** mit den Standardvariablen `OTEL_*`. Ohne diese Variablen wird nichts gesendet. Siehe [Observability](/docs/operate/observability/).

## Releases

- **Halten Sie Produktion abgesichert.** Produktion ändert sich nur über eine freigegebene Promotion, und niemand kann die eigene Anfrage freigeben. Erhöhen Sie `minApprovals` auf 2, wenn eine Freigabe durch einen Reviewer nicht genügt. Siehe [Berechtigungen](/docs/reference/permissions/).
- **Aktivieren Sie Staging** mit einer `Environment`-Datei, damit Produktion nur eine Version akzeptiert, die dort bestanden hat.
- **Rollen Sie schrittweise aus** mit einem Canary- oder Blue/Green-Rollout. Siehe [Eine Version schrittweise freigeben](/docs/operate/release-gradually/).

## Fleets und der Edge

- **Installieren Sie die Control Plane und die Data Plane einer Fleet als zwei Releases in zwei Namespaces.** Der Cluster einer Fleet braucht die Control Plane nicht. Siehe die [Hinweise zum Installations-Chart](https://github.com/robotelos/robotelos/blob/main/deploy/helm/README.md).
- **Behandeln Sie die Fleet-Zugangsdaten als Geheimnis.** Sie liegen nur im Cluster der Fleet. Die Control Plane speichert deren SHA-256 und sonst nichts.
- **Aktivieren Sie Mutual TLS**, wenn die Verbindung ein Netz durchquert, das Sie nicht kontrollieren. Siehe [So funktioniert die Fleet-Synchronisierung](/docs/concepts/fleets/how-it-works/).
- **Fleets laufen nur auf Kubernetes.**

## Was noch nicht bereit ist

| Bereich | Stand |
|---|---|
| Anmeldung über Ihren OIDC-Provider | Experimentell. Die statische Token-Datei ist der stabile Zugang |
| Orchestrierung von Zielen, Modellzugriff, Fleet-Synchronisierung, Voice | Experimentell |
| Agent-Substrate-Hosting | Auf einem Live-Cluster nicht verifiziert |
| Ausliefern freigegebener Versionen vom Gateway | Geplant |

Die vollständige Liste finden Sie unter [Was Sie heute tun können](/docs/overview/status/) und in der [Roadmap](/docs/project/roadmap/).

## Nächste Schritte

- [Sicherheit](/docs/operate/security/)
- [Fehlerbehebung](/docs/troubleshooting/common-problems/)
- [Support](/docs/troubleshooting/support/)
