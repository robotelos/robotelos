---
title: "Voice AI und Telekommunikation"
description: "Natürliche Sprachinteraktion auf strukturierter Arbeit, die über das Gespräch hinaus weiterläuft."
weight: 3
type: solutions
params:
  tag: "Voice AI und Telekommunikation"
  headline: "Gespräche in Echtzeit. Intelligenz mit langem Atem."
  mascot: "voice"
  card: "Voice mit niedriger Latenz vorn, dauerhafte Arbeit dahinter."
  illustration: "story-voice-multimodal"
  alt: "Ein Sprachanruf mit synchronisierter visueller Oberfläche und dauerhafter Arbeit dahinter"
problem:
  title: "Ein Anruf ist kurz. Die Arbeit, die er auslöst, nicht."
  paragraphs:
    - "Voice braucht Antworten in Hunderten von Millisekunden. Buchungen, Erstattungen und Diagnosen dauern Minuten oder Tage und hängen von Diensten ab, die vielleicht erst antworten, wenn der Anrufer längst aufgelegt hat."
    - "Beides auf einen Pfad zu legen erzwingt einen schlechten Kompromiss: Entweder wartet jedes gesprochene Wort auf einen Datenbankschreibvorgang, oder die Arbeit verschwindet mit dem Anruf."
scenario:
  title: "Ein Anruf, der Arbeit startet, die Sie später prüfen können"
  steps:
    - who: "Anrufer"
      text: "Bittet um einen Tisch, während er mit einem Freund spricht. Der Agent erkennt die Anfrage im Smalltalk und bestätigt sie."
    - who: "Voice-Pfad"
      text: "Streamt Fortschritt und Präsenz mit eigenen, kurzlebigen Regeln. Der Hot Path wird nicht bei jedem Schritt dauerhaft geschrieben."
    - who: "Anrufbildschirm"
      text: "Zeigt Restaurantoptionen und eine Schaltfläche Freigeben, synchron zu dem, was der Agent sagt."
    - who: "Nach dem Anruf"
      text: "Das angenommene Ziel läuft weiter. Ruft der Anrufer erneut an, berichtet der Agent, was bestätigt ist und was noch aussteht."
fit:
  yes:
    - "Gesprochene Antworten müssen in Hunderten von Millisekunden kommen, während die ausgelöste Arbeit Minuten oder Tage dauert."
    - "Ein Anrufer kann erneut anrufen und erwartet einen Statusbericht."
    - "Ein Anrufbildschirm oder eine Mobile-App soll zeigen, was der Agent sagt."
  no:
    - "Sie brauchen einen Telefonie-Carrier. Robotelos nimmt über ein LiveKit-Voice-Gateway an Anrufen teil und stellt kein Telefonnetz bereit."
capabilities:
  - name: "Getrennte Hot und Durable Paths"
    text: "Flüchtiger Fortschritt und Präsenz haben eigene, kurzlebige Regeln, getrennt von angenommenen Änderungen, die dauerhaft sind."
    maturity: conversation-protocol
  - name: "Voice-Gateway"
    text: "Ein LiveKit-basiertes Gateway tritt der Unterhaltung als Client bei."
    maturity: voice
  - name: "Arbeit über den Anruf hinaus"
    text: "Ziele werden von der Engine übernommen, nicht von der Anrufsitzung."
    maturity: durable-engine
  - name: "Echtzeit-Medien im Protokoll"
    text: "Dieselben Nachrichten über Echtzeit-Transporte für Voice und Video."
    maturity: realtime-media
architecture:
  text: "Interaktion mit niedriger Latenz läuft im Voice-Gateway und im Unterhaltungs-Stream; angenommene Arbeit läuft in der Engine mit ihrem Operations-Ledger. Beide treffen sich in der Unterhaltung, nicht in der Audio-Pipeline."
  links:
    - { label: "Unterhaltungen", url: "docs/concepts/conversations/" }
    - { label: "Ausführungsmodell", url: "docs/concepts/execution-model/" }
next:
  label: "Das Unterhaltungsmodell lesen"
  url: "docs/concepts/conversations/"
  text: "Sehen Sie, wie Nachrichten, Fortschritt und Ergebnisse zu jedem Client gelangen."
related: [customer-service, persistent-assistants]
---
