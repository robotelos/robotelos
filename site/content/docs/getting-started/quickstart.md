---
title: "Quickstart"
description: "Run Robotelos on your machine with the robotelos command-line tool, and chat with an agent."
weight: 2
aliases:
  - /docs/get-started/quickstart/
---

This guide gets a complete Robotelos instance running on your machine and shows you how to talk to it. You need Docker. Step 1 downloads the programs from a signed pre-release, so you do not need Go. To build them yourself, see [Build from source](#build-from-source). When you have talked to the built-in agent, [create your own](/docs/getting-started/create-your-first-agent/): in the console, with `robotelos apply -f`, or by asking Claude.

## Step 1: Get the tools

> **Pre-release.** The tools come from the `snapshot` release. It is a development build, rebuilt on every change to `main`. It is not a supported version and not for production. Its files are replaced without notice, so the file names below are examples: read the current ones from `checksums.txt`. The three archives are about 150 MB together.

The release is public, so you need no login. Download `checksums.txt` and its signature first, and check the signature with `cosign` before you trust anything else. If a check fails, stop and do not run the files.

Create the download folder first:

```powershell
New-Item -ItemType Directory C:\robotelos\dl -Force | Out-Null
```

```bash
mkdir -p ~/robotelos/dl
```

You need `cosign`: a single file from the [sigstore/cosign releases](https://github.com/sigstore/cosign/releases). Download the file for your system (`cosign-windows-amd64.exe`, for example), and `cosign_checksums.txt` from the same release. Compare the SHA-256 of the file with its line there. Put the file in `C:\robotelos\dl` on Windows, named `cosign-windows-amd64.exe`, and in `~/robotelos/dl` on Linux and macOS, named `cosign` (run `chmod +x cosign` there).

**Windows (PowerShell).** This block downloads, checks and unpacks. It stops with an error when the signature or a checksum is wrong, and then nothing is unpacked. The commands come from [Install from published artifacts](/docs/getting-started/install/), where they were run in Windows PowerShell 5.1. The changes that make the block stop on a failed check were not run.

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

The version line names the snapshot, for example `robotelos 0.0.0-dev.504+e955622`. The files are `robotelos.exe` and `robotelos-chat.exe`, and you run them as `.\robotelos.exe`. Run every command below from `C:\robotelos\bin`. The block leaves you in that folder. In a new PowerShell window, change to it first with `Set-Location C:\robotelos\bin`.

**Linux and macOS.** These commands were not tested. Set `os` to `linux` or `darwin`, and `arch` to `amd64` or `arm64`. The block uses `sha256sum` where it exists, and `shasum -a 256` on macOS.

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

The block runs in its own `bash`, so it cannot change the directory of your shell. Change into the unpack folder yourself, and run every command below from there, as `./robotelos` and `./robotelos-chat`:

```bash
cd ~/robotelos/bin
```

All three archives go into one folder on purpose. `dev up` looks for the server programs next to `robotelos`, and refuses a program of another version.

**What has been run.** From these downloads, on Windows, the install page ran the download, the signature and checksum check, `dev up` with two PostgreSQL containers of your own, sign-in, a chat with the built-in agent, and `dev down`. The default `dev up` in Step 3 (it starts its own containers), chatting in Step 4, and the `run ls -la` approval have not been run from the downloaded files. Typing a line at the chat prompt was not tested. Linux and macOS were not tested.

## Step 2: Check your machine

```bash
./robotelos dev doctor
```

The command checks Docker, the configuration folder and the ports Robotelos uses. It lists every problem at once. If something fails, fix it and run the command again.

## Step 3: Start the instance

```bash
./robotelos dev up
```

This starts a PostgreSQL database in Docker, applies the database setup, and starts the gateway with a built-in mock agent. It also starts sign-in: the control plane with its own database and a Keycloak container with one user, `dev`. Its password is in `~/.robotelos/dev/credentials/dev-user-password`; the command prints that path, never the password, and the command to sign in from the CLI. The `dev` user administers the platform. Keycloak is made again at each start, so sign in again after a restart. If you only want to chat, add `--no-control-plane`. Leave this terminal open. The gateway is listening on:

- `127.0.0.1:8787` for HTTP and WebSocket
- `127.0.0.1:8788` for gRPC

`dev up` touches only Docker containers and volumes that it created itself. If a container or volume with one of its names belongs to something else, it names it and changes nothing. If it is your own PostgreSQL data volume from an earlier version of `dev up`, take it over once with `./robotelos dev up --adopt-database`. This takes over only the data database. The control-plane database of an earlier version is already recorded and normally needs nothing. A control-plane volume that is not recorded is refused, and the message names it: free the names, or give the control plane another PostgreSQL with `--control-database-url-file`. Do not delete a volume to get past a refusal unless you accept losing all data in it: `docker volume rm` removes it for good.

The command also saves a connection called `dev` and makes it the current one. Open a second terminal and change to the same folder again (`cd ~/robotelos/bin`, or `Set-Location C:\robotelos\bin` on Windows), because a new terminal does not keep the folder. Check the connection there:

```bash
./robotelos context list
```

The line marked `*` is the current instance.

## Step 4: Chat with the agent

In the second terminal, connect with the development token that `dev up` saved:

```bash
./robotelos-chat --transport sse --url http://127.0.0.1:8787
```

The client reads that token from `~/.robotelos/dev/token` by itself. To use another token, set it first: `export ROBOTELOS_TOKEN=...` (PowerShell: `$env:ROBOTELOS_TOKEN = '...'`).

Type a message and the mock agent answers. Now type:

```text
run ls -la
```

The agent asks for your approval before it runs the command.

## Step 5: Stop, and clean up

Press Ctrl-C in the first terminal to stop the gateway and the control plane. The PostgreSQL containers and the Keycloak container keep running, and the databases keep their data, so the next `dev up` is quick. To remove these containers:

```bash
./robotelos dev down
```

Add `--volumes` to also delete the data. This deletes only the volumes that `dev up` created. A volume you adopted is kept, and `dev down` prints the `docker volume rm` command that deletes it.

## Build from source

To change the code, or to run on a system without a download, build the programs yourself. You need Go 1.27 (the version pinned in `go.mod`). Build all five from the same commit, because `dev up` refuses a program of another version:

```bash
git clone https://github.com/robotelos/robotelos.git
cd robotelos
go build -o bin/ ./cmd/robotelos ./cmd/robotelos-chat ./cmd/robotelos-migrate ./cmd/robotelos-data-plane ./cmd/robotelos-control-plane
```

The programs are in `bin/`, next to each other. Run the commands of this guide from that folder. On Windows, the files end in `.exe`.

## Next steps

{{< gopher pose="celebrate" >}}

- [Create your first agent](/docs/getting-started/create-your-first-agent/) in the console, on the command line or with Claude.
- Ship it to production with [Ship an agent](/docs/operate/ship-an-agent/).
- See every command in the [Command-line tools reference](/docs/reference/cli/).
- Stuck? See [Troubleshooting](/docs/troubleshooting/common-problems/).
