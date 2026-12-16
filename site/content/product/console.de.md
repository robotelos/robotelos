---
title: "Console"
description: "Ein Browser-Arbeitsbereich für Konten, Agents, Kataloge und Einstellungen, mit Anmeldung über Ihren OIDC-Provider."
weight: 10
tag: "Selbst gehostet"
headline: "Den Arbeitsbereich auf eigener Infrastruktur betreiben"
mascot: "console"
cta:
  - label: "Quickstart"
    url: "/docs/getting-started/quickstart/"
    primary: true
  - label: "Architektur"
    url: "/docs/concepts/architecture/"
---

Die Console ist die Bedienoberfläche der Control Plane für Betreiber: Konten, Mitglieder, Agent-Kataloge, Releases und persönliche Profilabläufe. Sie nutzt dieselbe API wie die CLI und der MCP-Server. Eine separate Admin-API gibt es nicht.

## Einsatz

- Sie verwalten Agents und Rollouts im Alltag im Browser.
- Teams brauchen OIDC-Anmeldung gegen Ihren IdP.
- Sie wollen Parität mit skriptgesteuerten Operationen der Control API.

## Wo sie läuft

Auf Ihrem Laptop oder Cluster, gegen ein Gateway, das Sie selbst betreiben. Eine verpflichtende gehostete Console gibt es im Open-Source-Pfad derzeit nicht.

## Weiterlesen

- [Quickstart](/docs/getting-started/quickstart/): Gateway und Console lokal starten.
- [Berechtigungen](/docs/reference/permissions/): Kontorollen und was jede darf.
