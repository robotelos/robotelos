---
title: "Omnichannel-Kundenservice"
description: "Ein Kunde wechselt zwischen Chat, Voice und Mobile, ohne die laufende Aufgabe zu verlieren."
weight: 2
type: solutions
params:
  tag: "Omnichannel-Kundenservice"
  headline: "Eine Customer Journey. Keine Sammlung von Kanälen."
  mascot: "headset"
  card: "Kontext und offene Arbeit folgen dem Kunden über alle Kanäle."
  illustration: "story-customer-journey"
  alt: "Eine Customer Journey vom Chat über Voice bis zur Freigabe auf dem Smartphone"
problem:
  title: "Kanäle haben ihr eigenes Gedächtnis"
  paragraphs:
    - "Ein Kunde schildert im Chat eine doppelte Abbuchung, ruft an, als der Chat stockt, und erklärt alles noch einmal. Jeder Kanal hält seine eigene Kopie der Unterhaltung, also weiß der Agent am Telefon nicht, dass eine Erstattung bereits geprüft wird."
    - "Der schwierigere Teil ist die Arbeit hinter den Worten. Ein bestätigter Tarifwechsel zum nächsten Monat und eine strittige Abbuchung in Prüfung laufen unterschiedlich schnell, und nur der Kontoinhaber darf den Wechsel freigeben."
scenario:
  title: "Drei Anliegen in einer Service-Journey"
  steps:
    - who: "Kunde im Chat"
      text: "Fragt, warum ein Zusatzpaket doppelt berechnet wurde, und möchte ab nächstem Monat in einen günstigeren Tarif wechseln."
    - who: "Kunde am Telefon"
      text: "Macht per Voice weiter. Der Agent liest dieselben offenen Anliegen, statt einer zwischen Systemen übergebenen Zusammenfassung."
    - who: "Kunde mobil"
      text: "Erhält das Tarifangebot als interaktive Oberfläche und gibt es frei. Die Freigabe wird nur vom Kontoinhaber akzeptiert."
    - who: "Die Plattform"
      text: "Bestätigt den Tarifwechsel zum Ersten des nächsten Monats, während die strittige Abbuchung in Prüfung bleibt, weil beide nicht voneinander abhängen."
fit:
  yes:
    - "Kunden wechseln in einem Fall zwischen Chat, Voice und Mobile."
    - "Manche Anliegen brauchen die Freigabe des Kontoinhabers, andere müssen unabhängig weiterlaufen."
    - "Ein Agent auf jedem Kanal muss dieselbe offene Arbeit sehen, nicht eine Zusammenfassung."
  no:
    - "Sie brauchen ein führendes Ticketsystem. Robotelos hält Unterhaltungen und Arbeit und ersetzt Ihr CRM nicht."
capabilities:
  - name: "Gemeinsamer Unterhaltungszustand"
    text: "Jeder Kanal ist Client derselben Unterhaltung mit lückenlosem, wiedergebbarem Verlauf."
    maturity: conversation-protocol
  - name: "Generative UI für Entscheidungen"
    text: "Freigaben erscheinen als A2UI-Oberflächen, mit Klartext-Fallback für Kanäle, die sie nicht darstellen können."
    maturity: a2ui-surfaces
  - name: "Autorisierte Antwortende"
    text: "Eine Freigabe benennt, wer sie beantworten darf; die Antwort von jemand anderem oder eine verspätete wird abgelehnt."
    maturity: approvals
  - name: "Voice als weiterer Client"
    text: "Ein Voice-Gateway tritt derselben Unterhaltung bei, statt einen separaten Bot zu betreiben."
    maturity: voice
architecture:
  text: "Kanäle verbinden sich über das Unterhaltungsprotokoll per SSE, WebSocket oder gRPC. Das Gateway führt pro Unterhaltung einen Feed in PostgreSQL; jeder Kanal abonniert ab seinem eigenen Cursor."
  links:
    - { label: "Unterhaltungen", url: "docs/concepts/conversations/" }
    - { label: "Freigaben", url: "docs/concepts/approvals/" }
    - { label: "Transporte", url: "docs/specification/transports/" }
next:
  label: "Ersten Agent erstellen"
  url: "docs/getting-started/create-your-first-agent/"
  text: "In der Web-Console, mit dem Befehl robotelos oder indem Sie Claude fragen."
related: [voice, persistent-assistants]
---
