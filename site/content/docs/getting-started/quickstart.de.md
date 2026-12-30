---
title: "Quickstart"
description: "Betreiben Sie Robotelos auf Ihrem Rechner mit dem Kommandozeilentool robotelos und chatten Sie mit einem Agent."
weight: 2
aliases:
  - /docs/get-started/quickstart/
---

Diese Anleitung bringt eine vollständige Robotelos-Instanz auf Ihrem Rechner zum Laufen und zeigt, wie Sie mit ihr sprechen. Sie brauchen Docker. Schritt 1 lädt die Programme aus einem signierten Pre-Release herunter, Go brauchen Sie dafür nicht. Wenn Sie die Programme selbst bauen möchten, lesen Sie den Abschnitt „Aus dem Quellcode bauen“ weiter unten. Wenn Sie mit dem eingebauten Agent gesprochen haben, [erstellen Sie Ihren eigenen](/docs/getting-started/create-your-first-agent/): in der Console, mit `robotelos apply -f` oder indem Sie Claude darum bitten.

## Schritt 1: Die Tools beschaffen

> **Pre-Release.** Die Tools stammen aus dem Release `snapshot`. Das ist ein Entwicklungsstand, der bei jeder Änderung an `main` neu gebaut wird. Er ist keine unterstützte Version und nicht für die Produktion gedacht. Seine Dateien werden ohne Ankündigung ersetzt, die Dateinamen unten sind also Beispiele: Lesen Sie die aktuellen aus `checksums.txt`. Die drei Archive sind zusammen etwa 150 MB groß.

Der Release ist öffentlich, Sie brauchen keine Anmeldung. Laden Sie zuerst `checksums.txt` und die zugehörige Signatur herunter und prüfen Sie die Signatur mit `cosign`, bevor Sie irgendetwas anderem vertrauen. Schlägt eine Prüfung fehl, hören Sie auf und führen Sie die Dateien nicht aus.

Legen Sie zuerst den Download-Ordner an:

```powershell
New-Item -ItemType Directory C:\robotelos\dl -Force | Out-Null
```

```bash
mkdir -p ~/robotelos/dl
```

Sie brauchen `cosign`: eine einzelne Datei aus den [sigstore/cosign-Releases](https://github.com/sigstore/cosign/releases). Laden Sie die Datei für Ihr System herunter (zum Beispiel `cosign-windows-amd64.exe`) und `cosign_checksums.txt` aus demselben Release. Vergleichen Sie den SHA-256 der Datei mit ihrer Zeile dort. Legen Sie die Datei unter Windows in `C:\robotelos\dl` ab, als `cosign-windows-amd64.exe`, und unter Linux und macOS in `~/robotelos/dl`, als `cosign` (dort mit `chmod +x cosign`).

**Windows (PowerShell).** Dieser Block lädt herunter, prüft und entpackt. Er bricht mit einem Fehler ab, wenn die Signatur oder eine Prüfsumme nicht stimmt, und dann wird nichts entpackt. Die Befehle stammen aus [Aus veröffentlichten Artefakten installieren](/docs/getting-started/install/) (Seite auf Englisch), wo sie in Windows PowerShell 5.1 ausgeführt wurden. Die Änderungen, die den Block bei einer fehlgeschlagenen Prüfung anhalten, wurden nicht ausgeführt.

```powershell
& {
  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue'
  $dl = 'C:\robotelos\dl'
  $bin = 'C:\robotelos\bin'
  New-Item -ItemType Directory $dl, $bin, 'C:\robotelos\tuf' -Force | Out-Null
  Set-Location $dl
  $base = 'https://github.com/robotelos/robotelos/releases/download/snapshot'
  Invoke-WebRequest "$base/checksums.txt" -OutFile checksums.txt
  Invoke-WebRequest "$base/checksums.txt.sigstore.json" -OutFile checksums.txt.sigstore.json

  # 1. The signature comes first. Only the snapshot workflow on main is accepted.
  $env:TUF_ROOT = 'C:\robotelos\tuf'
  .\cosign-windows-amd64.exe verify-blob checksums.txt `
    --bundle checksums.txt.sigstore.json `
    --certificate-identity 'https://github.com/robotelos/robotelos/.github/workflows/snapshot.yml@refs/heads/main' `
    --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'
  if ($LASTEXITCODE -ne 0) { throw 'The signature check failed. Stop here.' }

  # 2. Read the archive names from the signed file, and download them.
  $names = @(Get-Content checksums.txt | ForEach-Object { ($_ -split '\s+')[1] } |
    Where-Object { $_ -match '^(robotelos|robotelos-server|robotelos-tools)_.*_windows_amd64\.zip$' })
  if ($names.Count -ne 3) { throw "Expected 3 archives in checksums.txt, found $($names.Count)." }
  foreach ($n in $names) { Invoke-WebRequest "$base/$([uri]::EscapeDataString($n))" -OutFile $n }

  # 3. Compare each archive with its line in checksums.txt.
  foreach ($n in $names) {
    $want = ((Get-Content checksums.txt | Where-Object { $_ -match [regex]::Escape($n) + '$' }) -split '\s+')[0]
    $got = (Get-FileHash $n -Algorithm SHA256).Hash.ToLower()
    if ($got -ne $want) { throw "Checksum mismatch for $n. Stop here." }
  }

  # 4. Unpack all three into one folder.
  foreach ($n in $names) { Expand-Archive $n -DestinationPath $bin -Force }
  & "$bin\robotelos.exe" version
  Set-Location $bin
}
```

Die Versionszeile nennt den Snapshot, zum Beispiel `robotelos 0.0.0-dev.504+e955622`. Die Dateien heißen `robotelos.exe` und `robotelos-chat.exe`, und Sie starten sie als `.\robotelos.exe`. Führen Sie alle folgenden Befehle in `C:\robotelos\bin` aus. Der Block lässt Sie in diesem Ordner. In einem neuen PowerShell-Fenster wechseln Sie zuerst mit `Set-Location C:\robotelos\bin` dorthin.

**Linux und macOS.** Diese Befehle wurden nicht getestet. Setzen Sie `os` auf `linux` oder `darwin` und `arch` auf `amd64` oder `arm64`. Der Block nutzt `sha256sum`, wo es das gibt, und unter macOS `shasum -a 256`.

```bash
bash <<'EOF'
  set -eu
  os=linux      # linux or darwin
  arch=amd64    # amd64 or arm64
  base=https://github.com/robotelos/robotelos/releases/download/snapshot
  mkdir -p "$HOME/robotelos/dl" "$HOME/robotelos/bin"
  cd "$HOME/robotelos/dl"
  curl -fsSL -o checksums.txt "$base/checksums.txt"
  curl -fsSL -o checksums.txt.sigstore.json "$base/checksums.txt.sigstore.json"

  # 1. The signature comes first. Only the snapshot workflow on main is accepted.
  ./cosign verify-blob checksums.txt \
    --bundle checksums.txt.sigstore.json \
    --certificate-identity 'https://github.com/robotelos/robotelos/.github/workflows/snapshot.yml@refs/heads/main' \
    --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'

  # 2. Read the archive names from the signed file, and download them.
  names=$(awk -v s="_${os}_${arch}.tar.gz" \
    '$2 ~ /^(robotelos|robotelos-server|robotelos-tools)_/ && substr($2, length($2) - length(s) + 1) == s { print $2 }' checksums.txt)
  [ "$(printf '%s\n' "$names" | wc -l)" -eq 3 ] || { echo "Expected 3 archives in checksums.txt." >&2; exit 1; }
  for n in $names; do
    curl -fsSL -o "$n" "$base/$(printf '%s' "$n" | sed 's/+/%2B/g')"
  done

  # 3. Compare each archive with its line in checksums.txt.
  if command -v sha256sum >/dev/null 2>&1; then sum='sha256sum'; else sum='shasum -a 256'; fi
  for n in $names; do
    want=$(awk -v n="$n" '$2 == n { print $1 }' checksums.txt)
    got=$($sum "$n" | awk '{ print $1 }')
    [ "$got" = "$want" ] || { echo "Checksum mismatch for $n. Stop here." >&2; exit 1; }
  done

  # 4. Unpack all three into one folder.
  for n in $names; do tar -xzf "$n" -C "$HOME/robotelos/bin"; done
  "$HOME/robotelos/bin/robotelos" version
EOF
```

Der Block läuft in einer eigenen `bash` und kann das Verzeichnis Ihrer Shell nicht ändern. Wechseln Sie selbst in den Ordner mit den entpackten Programmen und führen Sie alle folgenden Befehle von dort aus, als `./robotelos` und `./robotelos-chat`:

```bash
cd ~/robotelos/bin
```

Alle drei Archive kommen mit Absicht in einen Ordner. `dev up` sucht die Serverprogramme neben `robotelos` und lehnt ein Programm mit einer anderen Version ab.

**Was ausgeführt wurde.** Aus diesen Downloads hat die Installationsseite unter Windows den Download, die Prüfung von Signatur und Prüfsummen, `dev up` mit zwei eigenen PostgreSQL-Containern, die Anmeldung, einen Chat mit dem eingebauten Agent und `dev down` ausgeführt. Das Standard-`dev up` aus Schritt 3 (es startet eigene Container), das Chatten in Schritt 4 und die Freigabe für `run ls -la` wurden mit den heruntergeladenen Dateien nicht ausgeführt. Eine Zeile am Chat-Prompt einzutippen wurde nicht getestet. Linux und macOS wurden nicht getestet.

## Schritt 2: Den Rechner prüfen

```bash
./robotelos dev doctor
```

Der Befehl prüft Docker, den Konfigurationsordner und die Ports, die Robotelos verwendet. Er listet alle Probleme auf einmal auf. Schlägt etwas fehl, beheben Sie es und führen Sie den Befehl erneut aus.

## Schritt 3: Die Instanz starten

```bash
./robotelos dev up
```

Das startet eine PostgreSQL-Datenbank in Docker, wendet das Datenbank-Setup an und startet den Gateway mit einem eingebauten Mock-Agent. Außerdem startet es die Anmeldung: die Control Plane mit eigener Datenbank und einen Keycloak-Container mit einem Benutzer, `dev`. Sein Passwort steht in `~/.robotelos/dev/credentials/dev-user-password`; der Befehl gibt diesen Pfad aus, nie das Passwort, und den Befehl für die Anmeldung über die CLI. Der Benutzer `dev` verwaltet die Plattform. Keycloak wird bei jedem Start neu erstellt, melden Sie sich nach einem Neustart also erneut an. Wenn Sie nur chatten möchten, ergänzen Sie `--no-control-plane`. Lassen Sie dieses Terminal geöffnet. Der Gateway lauscht auf:

- `127.0.0.1:8787` für HTTP und WebSocket
- `127.0.0.1:8788` für gRPC

`dev up` berührt nur Docker-Container und -Volumes, die es selbst angelegt hat. Gehört ein Container oder Volume mit einem seiner Namen etwas anderem, nennt es ihn und ändert nichts. Ist es Ihr eigenes PostgreSQL-Daten-Volume aus einer früheren Version von `dev up`, übernehmen Sie es einmal mit `./robotelos dev up --adopt-database`. Das übernimmt nur die Datendatenbank. Die Control-Plane-Datenbank einer früheren Version ist bereits vermerkt und braucht normalerweise nichts. Ein Control-Plane-Volume, das nicht vermerkt ist, wird abgelehnt, und die Meldung nennt es: Geben Sie die Namen frei, oder geben Sie der Control Plane mit `--control-database-url-file` ein anderes PostgreSQL. Löschen Sie kein Volume, um eine Ablehnung zu umgehen, außer Sie nehmen den Verlust aller Daten darin in Kauf: `docker volume rm` entfernt es endgültig.

Der Befehl speichert außerdem eine Verbindung namens `dev` und macht sie zur aktuellen. Öffnen Sie ein zweites Terminal und wechseln Sie dort wieder in denselben Ordner (`cd ~/robotelos/bin`, unter Windows `Set-Location C:\robotelos\bin`), denn ein neues Terminal behält den Ordner nicht. Prüfen Sie die Verbindung dort:

```bash
./robotelos context list
```

Die mit `*` markierte Zeile ist die aktuelle Instanz.

## Schritt 4: Mit dem Agent chatten

Verbinden Sie sich im zweiten Terminal mit dem Entwicklungstoken, das `dev up` gespeichert hat:

```bash
./robotelos-chat --transport sse --url http://127.0.0.1:8787
```

Der Client liest dieses Token selbst aus `~/.robotelos/dev/token`. Für ein anderes Token setzen Sie es vorher: `export ROBOTELOS_TOKEN=...` (PowerShell: `$env:ROBOTELOS_TOKEN = '...'`).

Geben Sie eine Nachricht ein, und der Mock-Agent antwortet. Geben Sie nun Folgendes ein:

```text
run ls -la
```

Der Agent bittet um Ihre Freigabe, bevor er den Befehl ausführt.

## Schritt 5: Beenden und aufräumen

Drücken Sie im ersten Terminal Strg-C, um den Gateway und die Control Plane zu beenden. Die PostgreSQL-Container und der Keycloak-Container laufen weiter, und die Datenbanken behalten ihre Daten, daher ist das nächste `dev up` schnell. So entfernen Sie diese Container:

```bash
./robotelos dev down
```

Mit `--volumes` löschen Sie zusätzlich die Daten. Das löscht nur die Volumes, die `dev up` angelegt hat. Ein übernommenes Volume bleibt erhalten, und `dev down` gibt den Befehl `docker volume rm` aus, der es löscht.

## Aus dem Quellcode bauen

Wenn Sie den Code ändern möchten oder ein System ohne Download haben, bauen Sie die Programme selbst. Sie brauchen Go 1.27 (die in `go.mod` festgelegte Version). Bauen Sie alle fünf aus demselben Commit, denn `dev up` lehnt ein Programm mit einer anderen Version ab:

```bash
git clone https://github.com/robotelos/robotelos.git
cd robotelos
go build -o bin/ ./cmd/robotelos ./cmd/robotelos-chat ./cmd/robotelos-migrate ./cmd/robotelos-data-plane ./cmd/robotelos-control-plane
```

Die Programme liegen nebeneinander in `bin/`. Führen Sie die Befehle dieser Anleitung in diesem Ordner aus. Unter Windows enden die Dateien auf `.exe`.

## Nächste Schritte

{{< gopher pose="celebrate" >}}

- [Ersten Agent erstellen](/docs/getting-started/create-your-first-agent/) in der Console, auf der Kommandozeile oder mit Claude.
- Bringen Sie ihn mit [Agent ausliefern](/docs/operate/ship-an-agent/) in Produktion.
- Alle Befehle finden Sie in der [Referenz der Kommandozeilentools](/docs/reference/cli/).
- Hängen Sie fest? Siehe [Fehlerbehebung](/docs/troubleshooting/common-problems/).
