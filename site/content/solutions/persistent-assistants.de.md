---
title: "Persistente KI-Assistenten"
description: "Ein Assistent, der mehrere Ziele verfolgt, Informationen sammelt, Freigaben einholt und geräteübergreifend weitermacht."
weight: 1
type: solutions
params:
  tag: "Persistente KI-Assistenten"
  headline: "Ein Assistent, der weiterarbeitet, auch wenn Sie gehen."
  mascot: "approve"
  card: "Ziele, die nach dem Ende der Unterhaltung weiterlaufen."
  illustration: "story-persistent-assistant"
  alt: "Ein persönlicher Assistent verfolgt mehrere Ziele über Sitzungen und Geräte hinweg"
problem:
  title: "Die meisten Assistenten hören auf, wenn Sie aufhören"
  paragraphs:
    - "Ein Chat-Assistent antwortet gut, solange Sie zusehen. Bitten Sie ihn, einen Tisch und ein Taxi zu buchen und einem Freund Bescheid zu geben, sobald der Tisch bestätigt ist, dann überdauert die Arbeit die Unterhaltung: Antworten kommen spät, ein Dienst reagiert nicht mehr, und Sie schließen den Tab."
    - "Wenn Sie zurückkommen, erwarten Sie einen Bericht: was passiert ist, was noch aussteht und welche Entscheidungen bei Ihnen liegen. Ein Chat-Transkript kann Ihnen nicht sagen, ob das Restaurant den Tisch wirklich gebucht hat."
scenario:
  title: "Ein Abend, in einer Unterhaltung organisiert"
  steps:
    - who: "Sie, am Laptop"
      text: "Bitten um einen Tisch für zwei um 19 Uhr in Bahnhofsnähe, ein Taxi dorthin und eine Nachricht an Maria, sobald der Tisch bestätigt ist. Der Assistent hält jetzt drei Ziele."
    - who: "Der Assistent"
      text: "Bucht das Taxi, das nur eine Adresse braucht. Hält die Nachricht an Maria zurück, denn ihr von einem unbestätigten Tisch zu erzählen, hieße, eine Vermutung als Tatsache weiterzugeben."
    - who: "Sie, am Smartphone"
      text: "Geben das Restaurantangebot und den Taxipreis getrennt frei. Die Freigabe des einen ist keine Freigabe des anderen."
    - who: "Die Plattform"
      text: "Verliert die Antwort des Restaurants. Der Tisch bleibt unbekannt statt fehlgeschlagen, sodass kein zweiter Tisch gebucht wird, solange der erste existieren könnte."
    - who: "Sie, eine Stunde später"
      text: "Fragen von einem beliebigen Gerät nach dem Stand. Das Taxi ist mit der Quittung des Anbieters bestätigt, der Tisch wird geprüft, und die Nachricht an Maria ist zurückgestellt."
fit:
  yes:
    - "Die Arbeit läuft weiter, nachdem der Nutzer den Tab geschlossen hat, und er erwartet bei der Rückkehr einen Bericht."
    - "Ein Assistent verfolgt mehrere voneinander abhängige Ziele, etwa einen Tisch, ein Taxi und eine Nachricht."
    - "Menschen beginnen auf einem Gerät und geben auf einem anderen frei."
  no:
    - "Der Assistent beantwortet nur Fragen innerhalb einer Sitzung und handelt nie in der Außenwelt."
capabilities:
  - name: "Ziele mit eigenem Zustand"
    text: "Jede Anfrage ist ein Ziel, das unabhängig von den anderen warten, weiterlaufen oder aufgegeben werden kann."
    maturity: goal-orchestration
  - name: "Unabhängige Ausführung"
    text: "Arbeit wird von einem Worker übernommen und in der Plattform erfasst, sodass das Schließen aller Clients nichts stoppt."
    maturity: durable-engine
  - name: "Freigaben an genaue Bedingungen gebunden"
    text: "Eine Antwort gilt für das Angebot, das Ihnen gezeigt wurde, und nur die erste gültige Antwort zählt."
    maturity: approvals
  - name: "Jedes Gerät, ein Zustand"
    text: "Laptop, Smartphone und Terminal folgen einem geordneten Stream und setzen ab ihrem eigenen Cursor fort."
    maturity: multi-client
architecture:
  text: "Das Gateway bedient die Unterhaltung; die Engine beansprucht den Lauf jedes Ziels, erfasst jede Operation vor dem Versand und klärt eine verlorene Antwort durch Nachfrage beim Anbieter. Clients bilden diesen Zustand nur ab."
  links:
    - { label: "Ausführungsmodell", url: "docs/concepts/execution-model/" }
    - { label: "Ziele und Planung", url: "docs/concepts/goals-and-planning/" }
    - { label: "Multi-Client", url: "docs/concepts/multi-client/" }
next:
  label: "Den Quickstart ausführen"
  url: "docs/getting-started/quickstart/"
  text: "Starten Sie eine lokale Instanz und erleben Sie in etwa fünf Minuten eine Freigabe in Aktion."
related: [customer-service, agentic-automation]
---
