---
title: "Ersten Agent erstellen"
description: "Erstellen Sie einen Agent in der Web-Console, mit der robotelos-Kommandozeile oder indem Sie Claude über den Robotelos-MCP-Server in einfacher Sprache darum bitten."
weight: 3
aliases:
  - /docs/build/
  - /docs/build/write-an-agent/
  - /docs/build/go-client/
  - /docs/build/examples/
  - /docs/build/examples/client-sdk/
  - /docs/build/examples/server-sdk/
  - /docs/examples/
  - /docs/examples/client-sdk/
  - /docs/examples/server-sdk/
  - /docs/guides/write-an-agent/
  - /docs/guides/go-client/
  - /docs/reference/agent-api/
---

Ein Agent in Robotelos ist etwas Benanntes mit einem bearbeitbaren **Entwurf**: welches Modell er verwendet, welchen Prompt, welche Tools und Skills und wie viele Schritte er machen darf. Sie schreiben kein Programm, um einen zu erstellen. Sie beschreiben ihn, die Plattform speichert die Beschreibung, friert sie beim Veröffentlichen als nummerierte **Version** ein und führt diese Version in einer **Umgebung** wie `dev` oder `prod` aus.

Dafür gibt es drei Wege. Alle drei verändern dasselbe, Sie können also in einem beginnen und in einem anderen weitermachen.

| Weg | Am besten, wenn | Voraussetzung |
|---|---|---|
| Die Web-Console | Sie durchklicken und sehen wollen, was es gibt | Eine laufende Console und ein Account zum Anmelden |
| Die Kommandozeile mit `robotelos apply -f` | Sie Agents in Git und in der CI haben wollen | Der Befehl `robotelos` und ein angemeldeter Kontext |
| Claude über den MCP-Server | Sie in einfacher Sprache sagen wollen, was Sie brauchen | Ein MCP-Client wie Claude Code und der Robotelos-MCP-Server |

{{% alert title="Erst mal ansehen?" color="info" %}}
Machen Sie die [Console-Tour](/tour/#tour-console): ein Durchklicken vom Projekt bis zu einem gesunden Rollout, ohne etwas zu installieren.
{{% /alert %}}

## Was Sie zuerst brauchen {#what-you-need-first}

Ein Agent verweist auf ein **Modell** und einen **Prompt**. Hat Ihr Account noch keine, legen Sie diese zuerst an. Sie werden gemeinsam genutzt, ein Prompt kann also viele Agents bedienen.

- **Modell:** welches KI-Modell aufgerufen wird und welche Zugangsdaten dafür gelten. Die Zugangsdaten sind nie Teil einer Datei. Sie setzen sie separat, damit sie nicht in Git landen.
- **Prompt:** die Anweisungen, von denen der Agent ausgeht.

Tools (MCP-Server) und Skills sind optional. Fügen Sie sie hinzu, wenn der Agent etwas bewirken soll.

{{% alert title="Alles ist eine Datei" color="info" %}}
Alles ist eine Datei, die Sie mit `robotelos apply -f` anwenden, damit Sie sie prüfen, in Git ablegen und wiederholen können: Agents, Versionen, Rollouts, Evaluierungen, Umgebungen, Modelle, Prompts, Skills und MCP-Server. Die separaten Create- und Update-Befehle dafür wurden ohne Aliase entfernt (`mcp-server update` und `mcp-server binding …` bleiben). Eine Datei benennt Dinge mit ihrem Namen: Eine Agent-Datei nennt Modell, Prompt, Persönlichkeit, Skills und Sub-Agents beim Namen, und `apply` löst jeden Namen zur aktuellen Version auf und zeigt sie an. Einen Prompt, ein Modell, einen Skill, einen MCP-Server oder einen Agent löschen Sie mit `robotelos delete KIND NAME`.
{{% /alert %}}

## Weg 1: die Web-Console {#way-1-the-web-console}

Die Console führt Sie mit Formularen durch alles. Klicken Sie zuerst die kurze Tour durch und folgen Sie dann den Schritten. Die Screenshots stammen aus einer lokalen Installation.

{{< ui-tour >}}

1. **Anmelden.** Öffnen Sie die Console und fahren Sie mit Ihrem Identity Provider fort. Die erste Anmeldung legt einen persönlichen Account an. Teams nutzen gemeinsame Accounts, genannt Projekte, die Sie anlegen oder per Einladung beitreten.

   ![Die Anmeldeseite der Console mit einer Schaltfläche, um mit Ihrem Identity Provider fortzufahren.](/images/create-agent/1-sign-in.png)

2. **Projekt anlegen oder auswählen.** Die Projektauswahl oben enthält *New Project*. Alles, was Sie unten anlegen, gehört zum ausgewählten Projekt.

   ![Der Dialog zum Einrichten eines Projekts mit einem Feld für den Projektnamen.](/images/create-agent/2-new-project.png)

3. **Modell und Prompt hinzufügen** unter *Resources*. Für ein Modell wählen Sie den Provider, die Modell-ID und, falls der Provider eines verlangt, Zugangsdaten. Einem Prompt geben Sie einen Namen und schreiben seinen Inhalt. Der Prompt enthält die Anweisungen, von denen der Agent ausgeht.

   ![Die Liste der AI Models mit einem Modell, seinem Provider, seiner Modell-ID und seinem Status.](/images/create-agent/3a-models.png)

   ![Die Liste der Prompts mit dem Support-Prompt, seinem Geltungsbereich und seiner Version.](/images/create-agent/3-prompt.png)

4. **Agent erstellen.** Wählen Sie unter *Agents* die Option *Create agent*. Ein Assistent mit fünf Schritten fragt nach der Identität (ein Name aus Kleinbuchstaben, Ziffern und Bindestrichen, eine Beschreibung, ein Geltungsbereich und eine Kategorie), dem Modell, dem Prompt und optionalen Skills und zeigt danach eine Zusammenfassung.

   ![Der erste Schritt des Agent-Assistenten mit Name, Beschreibung, Geltungsbereich und Kategorie.](/images/create-agent/4-agent-identity.png)

   ![Der Prüfschritt, bevor der Agent gespeichert wird.](/images/create-agent/5-agent-review.png)

5. **Ansehen, was Sie erstellt haben.** Nach dem Speichern öffnet sich der Agent auf seiner Seite *Instructions*, wo Sie den Prompt lesen und ändern können und auf den Nachbarseiten Skills und Tools hinzufügen. Die Console erstellt den Agent zusammen mit seinem ersten Release, v1.

   ![Die Agent-Seite nach dem Erstellen mit dem Prompt und dem Release v1.](/images/create-agent/6-agent-created.png)

   Unter *Releases* sehen Sie jedes Release mit Status und Digest, neben dem Arbeitsentwurf.

   ![Die Releases des Agents, v1 ist als aktuell markiert.](/images/create-agent/7-releases.png)

6. **Bereitstellen.** Unter *Distribution* und dann *Deployments* sehen Sie, wo jeder Agent läuft. Bei einem neuen Agent steht dort, dass noch nichts in `dev` bereitgestellt ist, samt dem Befehl, der das erledigt. Das Bereitstellen ist eine Datei, die Sie anwenden, genau wie auf der Kommandozeile, sodass Console und Kommandozeile konsistent bleiben. Die Rollout-Datei beschreibt [Agent ausliefern](/docs/operate/ship-an-agent/).

   ![Die Deployment-Seite der Umgebung dev: Es ist nichts bereitgestellt, dazu der Befehl zum Anwenden einer Rollout-Datei.](/images/create-agent/8-deploy-dev.png)

   Nachdem Sie die Rollout-Datei angewendet haben, zeigt dieselbe Seite das Release als synchronisiert und gesund auf seiner Fleet.

   ![Das Deployment-Board nach dem Rollout: Release v1 ist in dev synchronisiert und gesund, Produktion ist nicht bereitgestellt.](/images/create-agent/9-deployed-dev.png)

7. **Mit ihm sprechen.** Der *Agent Playground* ist ein Chatfenster für bereitgestellte Agents. In der aktuellen Entwicklungsinstallation stammen die angebotenen Agents aus einer Einstellung der Console (`NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS`) und nicht aus Ihren Rollouts, ein neuer Agent erscheint dort also nicht von selbst. Um heute mit Ihrem zu chatten, verwenden Sie `robotelos-chat` wie im [Quickstart](/docs/getting-started/quickstart/).

Die Console braucht eine Control Plane, einen Identity Provider und eine Datenbank. `robotelos dev up` startet diese auf Ihrem Rechner (siehe [Quickstart](/docs/getting-started/quickstart/)), die Console selbst aber nicht. Wie Sie die Console aus dem Repository starten, steht in der README im Ordner `ui/`. Es ist noch kein einzelner Befehl.

## Weg 2: die Kommandozeile {#way-2-the-command-line}

Die Kommandozeile arbeitet mit Dateien. Sie beschreiben eine Ressource, wenden sie an und lesen sie zurück:

```bash
robotelos apply -f FILE     # create or update what the file describes
robotelos get KIND [NAME]   # read it back, with its status
```

Dieselbe Datei zweimal anzuwenden ändert nichts, Sie können es also aus der CI ausführen.

1. **Verbinden.** Für eine lokale Instanz speichert `robotelos dev up` eine Verbindung namens `dev` und wählt sie aus. Für eine andere Instanz führen Sie `robotelos context set NAME --api ADDR --issuer URL --login --use` aus, danach `robotelos login` und `robotelos whoami`.
2. **Account wählen:** `robotelos account use ID`, oder fügen Sie einem Befehl `--account ID` hinzu.
3. **Sicherstellen, dass ein Modell und ein Prompt existieren.** Beides sind Dateien. Schreiben Sie für das Modell `model.yaml`:

   ```yaml
   apiVersion: robotelos.io/v1
   kind: Model
   metadata:
     name: main
   spec:
     type: chat
     provider: openai
     providerModelId: gpt-4o
     authStrategy: api_key
   ```

   `type` ist Pflicht. Die Datei ist der gesamte Zustand, ein optionales Feld, das Sie weglassen, wird also geleert. Sie hat keinen Schlüssel für Zugangsdaten, und auch aus `authConfig` sollten Sie Geheimnisse heraushalten. Führen Sie `robotelos apply -f model.yaml` aus. Es gibt `model/main created version 1` aus, und beim erneuten Ausführen `model/main unchanged version 1`. Setzen Sie danach die Zugangsdaten mit `robotelos model set-credential` (die Modell-ID steht in `robotelos model list`), aus einer Umgebungsvariablen oder einer Datei, nie aus einem Argument. Ein `contextWindow` oder `maxOutputTokens` muss 1 oder größer sein; lassen Sie den Schlüssel weg, um ihn zu leeren. Apply fasst die Zugangsdaten nie an, sie bleiben also nach späteren Anwendungen erhalten. Nun der Prompt. Schreiben Sie `prompt.yaml`:

   ```yaml
   apiVersion: robotelos.io/v1
   kind: Prompt
   metadata:
     name: support-prompt
   spec:
     type: chat
     content: You answer questions about our product, briefly and politely.
   ```

   Führen Sie dann `robotelos apply -f prompt.yaml` aus. Es gibt `prompt/support-prompt created version 1` aus. Beim erneuten Ausführen erscheint `prompt/support-prompt unchanged version 1`. Wenn Sie die Datei bearbeiten, gewinnt die Datei: Der gespeicherte Prompt wird zu dem, was die Datei sagt, und die Zeile lautet `prompt/support-prompt changed: was version 1 (updated_at ...), now version 2`. Fügen Sie unter `metadata` `scope: personal` hinzu für einen Prompt, den nur Sie sehen; ohne dies wird ein neuer Prompt mit dem Team geteilt.
   Auch ein Skill ist eine Datei, falls der Agent einen braucht. Schreiben Sie `skill.yaml` mit `apiVersion: robotelos.io/v1`, `kind: Skill`, `metadata.name` und unter `spec` einer `description`, dem Text `instructions` und optional `tools: [{server: NAME, tool: NAME}]`. Tools werden über MCP-Server und Tool-Namen angegeben, nicht über IDs, und müssen bereits synchronisiert sein (`robotelos mcp-server sync-tools`); ein Tool, das nie synchronisiert wurde, wird mit diesem Hinweis abgelehnt. Die Datei ist der gesamte Zustand, daher werden die Listen `tools` und `examples` und das Objekt `features`, die Sie weglassen, geleert. `robotelos apply -f skill.yaml` gibt `skill/NAME created version 1` aus, oder `unchanged version 1`, wenn sich nichts geändert hat. Apply benennt einen Skill nie um und verschiebt ihn nie zwischen Team und persönlich.

4. **Den Agent beschreiben** in einer Datei wie `support.yaml`:

   ```yaml
   apiVersion: robotelos.io/v1
   kind: Agent
   metadata:
     name: support
   spec:
     model: main
     prompt: support-prompt
     maxSteps: 20
   ```

   Lesen Sie sie Zeile für Zeile. `apiVersion` und `kind` sagen, um welche Art von Ressource es sich handelt. `metadata.name` ist der Name des Agents. Unter `spec` sind `model` und `prompt` Namen; `apply` löst jeden zur ID der aktuellen Version auf und speichert diese ID, sodass sich der Agent nie unter Ihnen verändert. Auch eine Versions-ID funktioniert, um eine genaue Version festzulegen. `maxSteps` begrenzt, wie viele Schritte ein Turn machen darf. Unbekannte Schlüssel werden abgelehnt, ein Tippfehler ist also ein Fehler und keine stille Nicht-Operation.
5. **Anwenden:** `robotelos apply -f support.yaml`. Danach zeigen `robotelos get agents` und `robotelos get draft support`, was gespeichert wurde.
6. **Veröffentlichen, ausrollen und ausprobieren.** Das Veröffentlichen ist eine weitere Datei vom Typ `AgentRelease`. Das Ausrollen nach `dev` ist eine Datei vom Typ `AgentRollout`. Beides steht in [Agent ausliefern](/docs/operate/ship-an-agent/). Um mit dem Ergebnis zu sprechen, verwenden Sie `robotelos-chat` wie im [Quickstart](/docs/getting-started/quickstart/).

## Weg 3: Claude fragen {#way-3-ask-claude}

Mit dem Robotelos-MCP-Server kann ein MCP-Client wie Claude Ihre Agents in einfacher Sprache verwalten. Er handelt als Sie: Was Sie in der Console tun dürfen, darf er auch, und nicht mehr.

**Claude Code verbinden** (der Server lauscht standardmäßig auf `127.0.0.1:8791`):

```bash
claude mcp add --transport http robotelos http://127.0.0.1:8791/mcp
```

Führen Sie dann `/mcp` in Claude Code aus und melden Sie sich an. Die Anmeldung läuft über Ihren Identity Provider, es gibt also kein Token einzufügen. Ein Client liest standardmäßig. Schreiben kann er erst, nachdem ein Administrator es erlaubt hat.

**Sagen Sie dann, was Sie brauchen**, zum Beispiel:

> Erstelle für unser Team einen Support-Agent namens `support-triage` mit unserem Standardmodell und dem Prompt `support`. Begrenze ihn auf 20 Schritte.

Im Hintergrund schlägt Claude Ihren Account, Ihre Modelle und Prompts nach und erstellt dann den Agent. Sie können in derselben Unterhaltung fortfahren:

> Füge den Ticket-MCP-Server hinzu, aber nur sein Suchtool.
>
> Zeig mir, was sich im Entwurf geändert hat.
>
> Erstelle eine Testversion, die ich in dev ausprobieren kann.
>
> Veröffentliche sie jetzt als Version.

Der MCP-Server kann Agents, Prompts, Skills, Modelle, MCP-Server und Test-Personas erstellen und bearbeiten, Versionen veröffentlichen und Vorschauversionen für dev erzeugen. Er kann noch keine Version in eine Umgebung ausrollen oder nach Produktion befördern. Nutzen Sie dafür die Console oder `robotelos apply -f`. Der Weg über Claude und Codex ist noch nicht mit jedem Client durchgängig getestet, rechnen Sie also mit Ecken und Kanten.

## Nächste Schritte {#next-steps}

- **Erst ansehen:** [Klicken Sie die Console-Tour durch](/tour/#tour-console), ohne Setup.
- **Ausrollen und befördern:** [Einen Agent vom Entwurf in die Produktion bringen](/docs/operate/ship-an-agent/).
- **Die Begriffe verstehen:** [Agents, Versionen und Umgebungen](/docs/concepts/agents-and-environments/).
- **Mit simulierten Personen testen:** [Ihr erstes Szenario](/docs/test/first-scenario/).
- **Einen Befehl nachschlagen:** [Kommandozeilentools](/docs/reference/cli/).
