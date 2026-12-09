---
title: "Interne Enterprise-Agent-Plattformen"
description: "Teams deployen und betreiben Agents über Umgebungen hinweg und teilen dabei Plattformfunktionen und Governance."
weight: 5
type: solutions
params:
  tag: "Enterprise-Agent-Plattformen"
  headline: "Ein Infrastrukturfundament für jedes Team."
  mascot: "architect"
  card: "Gemeinsame Infrastruktur, um Agents teamübergreifend zu bauen, auszuliefern und zu steuern."
  illustration: "story-enterprise-platform"
  alt: "Mehrere Teams liefern Agents über eine Control Plane an Fleets in verschiedenen Umgebungen aus"
problem:
  title: "Jedes Team baut seinen eigenen Agent-Stack"
  paragraphs:
    - "Ohne gemeinsames Fundament wählt jedes Team eigene Runtime, eigene Ablage für Unterhaltungen und eigenes Deployment-Skript. Security-Reviews beginnen jedes Mal bei null, und niemand kann sagen, welche Version welches Agents wo läuft."
    - "Ein Plattform-Team braucht einen einheitlichen Weg, Agents zu beschreiben, zwischen Umgebungen zu befördern und zu sehen, was tatsächlich läuft, ohne alle Teams auf einen Cluster zu zwingen."
scenario:
  title: "Vom Entwurf in die Produktion über Teams hinweg"
  steps:
    - who: "Produktteam"
      text: "Beschreibt einen Agent in einer Datei, hält sie in Git und wendet sie an. Dieselbe Datei zweimal anzuwenden ändert nichts."
    - who: "Plattform-Team"
      text: "Veröffentlicht eine unveränderliche Version, rollt sie auf dev aus, erfasst eine Evaluation und befördert sie per Canary in die Produktion."
    - who: "Fleet Agents"
      text: "Der Fleet Agent jeder Umgebung holt den Soll-Zustand, prüft den Release-Digest und meldet, was er angewendet hat."
    - who: "Security"
      text: "Kontobezogene Daten werden per Row-Level-Security durchgesetzt, und jede Änderung trägt ihren Urheber."
fit:
  yes:
    - "Mehrere Teams liefern Agents aus, und ein Plattform-Team muss wissen, welche Version wo läuft."
    - "Agents laufen in mehr als einem Cluster, einer Region oder einem Standort hinter einer Firewall."
    - "Security verlangt kontobezogene Daten und einen Nachweis, wer was geändert hat."
  no:
    - "Ein Team betreibt einen Agent an einem Ort. Eine einzelne Runtime kann genügen."
capabilities:
  - name: "Deklarative Ressourcen"
    text: "Agent, AgentRelease, AgentRollout, Evaluation und Environment, angewendet mit robotelos apply."
    maturity: declarative-resources
  - name: "Fleet-Abgleich"
    text: "Soll-Zustand pro Fleet, Digest-Prüfung und beobachteter Status."
    maturity: fleet-sync
  - name: "Mandantenisolation"
    text: "Konten in PostgreSQL per Row-Level-Security isoliert."
    maturity: tenant-isolation
  - name: "Observability"
    text: "OpenTelemetry-Spans und -Metriken für Läufe, Operationen und Modellaufrufe."
    maturity: opentelemetry
  - name: "Veröffentlichte Versionen ausliefern"
    text: "Gateways und Engines lassen Unterhaltungen nur für das gepinnte Release zu."
    maturity: serve-releases
architecture:
  text: "Die Control Plane hält Definitionen und Soll-Zustand in einer eigenen Datenbank. Jede Data Plane hält Unterhaltungen und Ausführung in einer anderen. Fleet Agents verbinden beide per Pull, nie per Push."
  links:
    - { label: "Agents und Umgebungen", url: "docs/concepts/agents-and-environments/" }
    - { label: "Fleet", url: "docs/concepts/fleets/" }
    - { label: "Schrittweise ausrollen", url: "docs/operate/release-gradually/" }
next:
  label: "Einen Agent ausliefern"
  url: "docs/operate/ship-an-agent/"
  text: "Bringen Sie einen Agent mit dem Befehl robotelos vom Entwurf in die Produktion."
related: [agentic-automation, customer-service]
---
