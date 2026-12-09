---
title: "Aus dem Terminal chatten"
description: "Starten Sie den lokalen Stack und chatten Sie über jeden Transport mit seinem Mock-Agent aus dem Terminal."
weight: 4
aliases:
  - /docs/examples/cli/
  - /docs/build/examples/cli/
---

Alle Befehle werden im Wurzelverzeichnis des Repositorys ausgeführt. Bauen Sie die Tools einmal mit `go build` oder starten Sie sie mit `go run`.

## Mit einem Server im Terminal chatten

Starten Sie den lokalen Stack mit seinem Mock-Agent. Er braucht Docker für PostgreSQL:

```bash
go run ./runtime/cmd/robotelos dev up
```

Öffnen Sie in einem zweiten Terminal eine Unterhaltung über SSE, den Standardtransport (der Client liest das Token, das `dev up` gespeichert hat):

```bash
go run ./protocol/cmd/robotelos-chat -transport sse
```

Geben Sie eine Nachricht ein, und der Mock-Agent antwortet. Geben Sie eine Nachricht ein, die mit `run ` beginnt, um eine Freigabe zu sehen:

```text
run ls -la
```

Der Agent bittet um Freigabe, bevor er den Befehl „ausführt“. Beantworten Sie sie von einem Client aus; das nächste Beispiel zeigt, wie.

Probieren Sie die anderen Transporte und Tokens aus:

```bash
go run ./protocol/cmd/robotelos-chat -transport ws                      # WebSocket
go run ./protocol/cmd/robotelos-chat -transport grpc                    # gRPC
go run ./protocol/cmd/robotelos-chat -token demo-bob                    # the second demo principal
```

## Nächste Schritte

- Wie Sie eine PostgreSQL-Datenbank migrieren, steht unter [Datenbankmigrationen](/docs/deploy/database-migrations/).
- Um eine vollständige lokale Instanz mit Docker zu betreiben (`robotelos dev doctor`, `up`, `status` und `down`), folgen Sie dem [Quickstart](/docs/getting-started/quickstart/).
- Um den Gateway selbst zu betreiben, mit Tokens und mehr als einem Replikat, siehe [Den Gateway betreiben](/docs/deploy/run-the-gateway/).
- Alle Befehle und Flags finden Sie in der [Kommandozeilenreferenz](/docs/reference/cli/).
