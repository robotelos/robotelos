---
title: "Erste Schritte"
description: "Ein geführter Weg für neue Nutzer: Robotelos verstehen, mit dem Kommandozeilentool robotelos betreiben, etwas bauen und das Modell kennenlernen."
weight: 2
aliases:
  - /docs/get-started/
no_list: true
---

Neu bei Robotelos? Folgen Sie diesen vier Schritten. Jeder dauert ein paar Minuten und baut auf dem vorherigen auf.

## 1. Verstehen, was Robotelos ist

Lesen Sie [Was ist Robotelos?](/docs/overview/what-is-robotelos/) für die Kurzfassung und danach [Warum Robotelos](/docs/overview/why-robotelos/) für das Problem, das es löst. Prüfen Sie [Anforderungen und Support](/docs/getting-started/requirements/), damit Sie wissen, was Ihr Rechner braucht.

## 2. Mit dem Tool `robotelos` betreiben

Der [Quickstart](/docs/getting-started/quickstart/) führt Sie durch das Kommandozeilentool. Sie prüfen Ihren Rechner, starten mit einem Befehl eine vollständige lokale Instanz und chatten in einem zweiten Terminal mit einem Agent. Mit Docker dauert das etwa fünf Minuten.

Die Befehle, die Sie am häufigsten verwenden:

```bash
./robotelos dev doctor        # check your machine
./robotelos dev up            # start a local instance
./robotelos-chat              # chat with it
./robotelos dev down          # stop the database when you are done
```

Jeder Befehl ist in der [Referenz der Kommandozeilentools](/docs/reference/cli/) beschrieben.

## 3. Eigenen Agent erstellen

[Ersten Agent erstellen](/docs/getting-started/create-your-first-agent/) zeigt die drei Wege: in der Web-Console, auf der Kommandozeile mit `robotelos apply -f` oder indem Sie Claude über den Robotelos-MCP-Server darum bitten. Sie schreiben kein Programm, um einen Agent zu erstellen. Danach [bringen Sie ihn in Produktion](/docs/operate/ship-an-agent/).

## 4. Das Modell kennenlernen

Lesen Sie die [Konzepte](/docs/concepts/) in der Reihenfolge, in der sie dort aufgeführt sind. Beginnen Sie mit der [Architektur](/docs/concepts/architecture/), dann mit den [Unterhaltungen](/docs/concepts/conversations/). Für genaue Regeln nutzen Sie die [Spezifikation](/docs/specification/). Bevor Sie eine Instanz mit anderen teilen, arbeiten Sie die [Hinweise für den Produktivbetrieb](/docs/getting-started/production-notes/) durch.
