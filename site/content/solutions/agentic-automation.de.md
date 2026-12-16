---
title: "Langlaufende agentische Automatisierung"
description: "Mehrstufige Arbeit mit Tools, externen Diensten, Freigaben, Fehlern und Wiederherstellung."
weight: 4
type: solutions
params:
  tag: "Agentische Automatisierung"
  headline: "Komplexe Arbeit, die Unterbrechungen übersteht."
  mascot: "gears"
  card: "Mehrstufige Arbeit mit Freigaben, Fehlern und Wiederherstellung."
  illustration: "story-agentic-automation"
  alt: "Mehrstufige Agentenarbeit mit Tools, einer Freigabe und Wiederherstellung nach einem Fehler"
problem:
  title: "Ein Retry kann mehr schaden als ein Fehler"
  paragraphs:
    - "Automatisierung ruft Dienste auf, die dem Agent nicht gehören. Bleibt eine Antwort aus, ist die Aktion vielleicht passiert, vielleicht nicht. Blindes Wiederholen kann zwei Tische buchen oder doppelt zahlen; Aufgeben kann eine Reservierung hinterlassen, von der niemand weiß."
    - "Ein Modell kann die Schritte vorschlagen, aber keine fehlende Tatsache liefern. Seine Pläne und Behauptungen brauchen Prüfungen im Code, bevor sie die Außenwelt erreichen."
scenario:
  title: "Eine Buchung ersetzen, ohne doppelt zu buchen"
  steps:
    - who: "Anfrage"
      text: "Das Abendessen vom Italiener auf Deutsch umstellen, während die Tischanfrage beim Italiener noch unbeantwortet ist."
    - who: "Planner"
      text: "Das Modell schlägt einen Plan vor. Code prüft Struktur, Daten und Werte gegen das tatsächlich Gesagte und kompiliert ihn."
    - who: "Behavior Tree"
      text: "Fragt zuerst die ursprüngliche Anfrage ab und blockiert die neue Buchung, solange die alte noch gelten könnte."
    - who: "Freigabe"
      text: "Eine Stornogebühr braucht Ihre Zustimmung. Der Plan wartet darauf, ohne einen Worker zu belegen."
    - who: "Wiederherstellung"
      text: "Ein Worker startet neu. Sein Ersatz baut den Zustand aus dem Protokoll wieder auf und macht mit denselben Operationsschlüsseln weiter."
fit:
  yes:
    - "Schritte rufen Dienste auf, die womöglich nicht antworten, und ein blinder Retry könnte doppelt buchen oder doppelt zahlen."
    - "Manche Aktionen brauchen vor der Ausführung eine menschliche Entscheidung."
    - "Sie müssen hinterher zeigen, was passiert ist, was unbekannt ist und warum."
  no:
    - "Die Arbeit ist ein einzelner, harmloser Aufruf, der sich gefahrlos wiederholen lässt."
capabilities:
  - name: "Vom Code geprüfte Vorschläge"
    text: "Schema-erzwungene Modellvorschläge, validiert und zu einem Plan mit Digest kompiliert; Reparaturversuche sind begrenzt."
    maturity: goal-orchestration
  - name: "Vor dem Versand erfasst"
    text: "Jeder externe Aufruf wird unter einem stabilen Schlüssel erfasst, bevor er gesendet wird; eine verlorene Antwort wird zu UNKNOWN."
    maturity: durable-engine
  - name: "Warten ist Arbeit"
    text: "Freigaben und Eingaben sind erfasste Wartezustände mit Ablauf, sodass ein Neustart sie nicht verliert."
    maturity: approvals
  - name: "Tools als verwaltete Ressourcen"
    text: "Capabilities und MCP-Tools werden deklariert, versioniert und wie Agents ausgerollt."
    maturity: capability-resources
architecture:
  text: "Die Engine beansprucht einen Lauf mit Fence-Epoche und Lease, übernimmt jede Entscheidung nur, wenn sich darunter nichts geändert hat, und klärt unsichere Ergebnisse über die Abfrage beim Anbieter."
  links:
    - { label: "Ausführungsmodell", url: "docs/concepts/execution-model/" }
    - { label: "Befehle und Quittungen", url: "docs/concepts/commands-and-receipts/" }
    - { label: "Ziele und Planung", url: "docs/concepts/goals-and-planning/" }
next:
  label: "Das Ausführungsmodell lesen"
  url: "docs/concepts/execution-model/"
  text: "Wie Operationen, Fencing und unbekannte Ergebnisse funktionieren und was nicht garantiert ist."
related: [persistent-assistants, agent-platforms]
---
