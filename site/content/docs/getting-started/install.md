---
title: "Install from published artifacts"
linkTitle: "Install from artifacts"
description: "Install a pre-release Robotelos snapshot from its published binaries or Helm charts, without building from source. Tested on Windows 11 with PowerShell."
weight: 6
---

This page installs Robotelos from the files the project publishes, so you do not need a source checkout or the Go toolchain. Part A runs the binaries on Windows. Part B installs the Helm charts on a throwaway kind cluster.

> **Pre-release.** The `snapshot` release follows `main`: a newer build replaces it, but not every change gets its own build. It is a development build, not a supported version, and it is not for production as it stands. Its files are replaced without notice, so the file names on this page are examples. Read the current names from `checksums.txt`.

## What was tested

- **Version:** snapshot `0.0.0-dev.504+e955622`, which was still the current snapshot when the download and verify commands below were run again without a login.
- **Machine:** Windows 11 with Docker. Windows PowerShell 5.1 ran every step except the chat, which ran in PowerShell 7.
- **Part A:** download, signature and checksum check, `dev up` with two PostgreSQL containers of your own, sign in, chat with the built-in mock agent, stop.
- **Part B:** both charts on a new kind cluster, and a check that the fleet opened a session.

Not tested: Linux, macOS, typing a line at the chat prompt, restarting the kind cluster, the console in a browser, a manual browser sign-in (the browser step was automated by a script), and sign-in or chat on the Helm install. The charts and the container images were not signature-checked. Only `checksums.txt` was.

On Linux and macOS, the [Quickstart](/docs/getting-started/quickstart/) uses `install.sh --snapshot` to install the verified preview binaries. The Windows preview uses the manual download below.

## Part A: run the binaries on Windows

You need Docker running, because `dev up` starts Keycloak in a container. You also need `cosign`: a single `cosign-windows-amd64.exe` from the [sigstore/cosign releases](https://github.com/sigstore/cosign/releases). The test used v3.1.7. Download `cosign_checksums.txt` from the same release, and compare the SHA-256 of the `.exe` (`Get-FileHash`) with its line there. Put the `.exe` in the download folder.

### Download without a login

The release is public. Any HTTPS client works. Read the current archive names from `checksums.txt` first.

```powershell
$ProgressPreference = 'SilentlyContinue'
New-Item -ItemType Directory C:\robotelos\dl -Force | Out-Null
Set-Location C:\robotelos\dl
$base = 'https://github.com/robotelos/robotelos/releases/download/snapshot'
Invoke-WebRequest "$base/checksums.txt" -OutFile checksums.txt
Invoke-WebRequest "$base/checksums.txt.sigstore.json" -OutFile checksums.txt.sigstore.json
$names = Get-Content checksums.txt | ForEach-Object { ($_ -split '\s+')[1] } |
  Where-Object { $_ -match '^(robotelos|robotelos-server|robotelos-tools)_.*_windows_amd64\.zip$' }
$names
foreach ($n in $names) { Invoke-WebRequest "$base/$([uri]::EscapeDataString($n))" -OutFile $n }
```

The three archives are about 150 MB together, so this takes a few minutes.

- `robotelos` holds the CLI.
- `robotelos-server` holds the control plane, data plane, fleet agent, MCP server and migrate programs. `dev up` needs them next to the CLI.
- `robotelos-tools` holds the developer tools: `robotelos-arc.exe`, `robotelos-chat.exe` and `robotelos-mcpmock.exe`.

### Verify the signature and the checksums

`checksums.txt` is signed by the snapshot workflow. The command below accepts only that workflow on `main`. Set `TUF_ROOT` to a folder you can write to: `cosign` fetches the Sigstore public trust root when it verifies.

```powershell
$env:TUF_ROOT = 'C:\robotelos\tuf'
.\cosign-windows-amd64.exe verify-blob checksums.txt `
  --bundle checksums.txt.sigstore.json `
  --certificate-identity 'https://github.com/robotelos/robotelos/.github/workflows/snapshot.yml@refs/heads/main' `
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'
```

Expect `Verified OK` and exit code 0. Then compare each archive with its line in `checksums.txt`:

```powershell
foreach ($n in $names) {
  $want = ((Get-Content checksums.txt | Where-Object { $_ -match [regex]::Escape($n) + '$' }) -split '\s+')[0]
  $got = (Get-FileHash $n -Algorithm SHA256).Hash.ToLower()
  "$n " + $(if ($got -eq $want) { 'OK' } else { 'MISMATCH' })
}
```

Every archive must say `OK`. A changed `checksums.txt` fails the signature check with `invalid signature`, and a changed archive no longer matches its hash. Do not run files that fail either check.

### Unpack

Unpack the CLI and the server archive into the same folder, and the tools into another:

```powershell
$bin = 'C:\robotelos\bin'
$sec = 'C:\robotelos\secrets'
Get-ChildItem robotelos_*.zip, robotelos-server_*.zip | ForEach-Object { Expand-Archive $_ -DestinationPath $bin -Force }
Get-ChildItem robotelos-tools_*.zip | ForEach-Object { Expand-Archive $_ -DestinationPath C:\robotelos\tools -Force }
& "$bin\robotelos.exe" version
```

The version line names the snapshot, for example `robotelos 0.0.0-dev.504+e955622`.

### Start two PostgreSQL containers

This test gave `dev up` two databases of its own, on two different servers. The commands generate a password into a file and print nothing secret. Use ports that are free on your machine.

```powershell
$sec = 'C:\robotelos\secrets'
New-Item -ItemType Directory $sec -Force | Out-Null
function New-Db($name, $port, $db, $urlfile) {
  $pw = -join ((48..57) + (97..122) | Get-Random -Count 24 | ForEach-Object { [char]$_ })
  $envFile = "$sec\$name.env"
  [IO.File]::WriteAllText($envFile, "POSTGRES_PASSWORD=$pw`nPOSTGRES_DB=$db`n")
  docker run -d --name $name --env-file $envFile -p "127.0.0.1:${port}:5432" postgres:16-alpine | Out-Null
  [IO.File]::WriteAllText($urlfile, "postgres://postgres:$pw@127.0.0.1:$port/${db}?sslmode=disable")
}
New-Db robotelos-db-data 15433 robotelos "$sec\db-data.url"
New-Db robotelos-db-control 15435 robotelos_control "$sec\db-control.url"
Start-Sleep 8   # let PostgreSQL finish starting before dev up
```

These files hold passwords. Keep them private.

`dev up` can also create PostgreSQL itself when you give no database options. That path was not tested. It creates the Docker volume `robotelos-dev-pgdata`. If a volume or container of that name exists that this installation did not create, `dev up` stops and changes nothing. If it is your own database from an earlier version, take it over once with `robotelos dev up --adopt-database`. `robotelos dev down --volumes` deletes only volumes that this installation created.

### Start the stack

`ROBOTELOS_CONFIG` is the path of a **file**, not a folder. Set it in every new terminal, or the CLI uses another configuration. The state goes to a `dev` folder next to the file.

```powershell
$env:ROBOTELOS_CONFIG = 'C:\robotelos\config.yaml'
& "$bin\robotelos.exe" dev up --context-name inst `
  --database-url-file "$sec\db-data.url" --control-database-url-file "$sec\db-control.url" `
  --http 127.0.0.1:18787 --grpc 127.0.0.1:18788 --web 127.0.0.1:18090 `
  --fleet-grpc 127.0.0.1:18443 --control-api 127.0.0.1:18444 --keycloak-port 18081
```

The command stays in the foreground, so open a second terminal for the next steps. The first start runs the migrations (about 25 seconds per database) and pulls the Keycloak image. Keycloak needs about two minutes to be ready. The command prints a line such as `context inst (current; token in ...\dev\token)` when the stack is ready.

`dev up` creates a Keycloak container named `robotelos-dev-keycloak`. If a container of that name exists that this configuration did not create, for example from another setup, `dev up` refuses to start. Remove or rename that container, or point `ROBOTELOS_CONFIG` at the setup that owns it.

### Sign in

In the second terminal, set the variables again, add a context for the signed-in user, and sign in:

```powershell
$env:ROBOTELOS_CONFIG = 'C:\robotelos\config.yaml'
$bin = 'C:\robotelos\bin'
$sec = 'C:\robotelos\secrets'
& "$bin\robotelos.exe" context set inst-admin --api 127.0.0.1:18444 `
  --issuer http://127.0.0.1:18081/realms/robotelos --web http://127.0.0.1:18090 --login --use
& "$bin\robotelos.exe" --context inst-admin login
```

`context set` only saves the context. `login` prints a URL and a code and waits. Open the URL in a browser and sign in as user `dev`. The password is in `C:\robotelos\dev\credentials\dev-user-password`. In the test, a script did this browser step, and a person did not. The sign-in finished with `Logged in to context inst-admin.` and `robotelos whoami` showed `dev@robotelos.localhost`.

### Chat with the mock agent

The chat program reads `ROBOTELOS_TOKEN` and `--url`. If you set neither, it reads `~/.robotelos/dev/token`, which belongs to an earlier `robotelos dev` stack, if you have one.

```powershell
$env:ROBOTELOS_TOKEN = (Get-Content C:\robotelos\dev\token -Raw).Trim()
& { "hello from the install test"; Start-Sleep 8 } | & C:\robotelos\tools\robotelos-chat.exe --transport sse --url http://127.0.0.1:18787
```

In PowerShell 7 this printed `[par_dev] hello from the install test` and then `You said: hello from the install test`: the built-in mock agent answers within a few seconds. The `Start-Sleep` keeps the input open until the answer arrives, because the program ends when its input ends. In Windows PowerShell 5.1 the same line printed only the header and no reply, so use PowerShell 7 for this step.

Typing a line yourself at the prompt was not tested. From the source, the program reads lines until end of input and prints `Ctrl-D to quit`. On Windows, end the input with Ctrl+Z and Enter, or stop the program with Ctrl+C. That is read from the code, not run.

### Stop

```powershell
$env:ROBOTELOS_CONFIG = 'C:\robotelos\config.yaml'
$bin = 'C:\robotelos\bin'
$sec = 'C:\robotelos\secrets'
& "$bin\robotelos.exe" --context inst-admin logout
& "$bin\robotelos.exe" dev down --database-url-file "$sec\db-data.url" --control-database-url-file "$sec\db-control.url"
docker stop robotelos-db-data robotelos-db-control
```

`dev down` stops the control plane and the data plane and removes the Keycloak container. It does not touch the two databases, which are yours. Do not add `--volumes`. Remove the two PostgreSQL containers yourself when you no longer need them.

## Part B: install the Helm charts on a kind cluster

> **Throwaway cluster only.** The chart defaults use published passwords and open NodePorts, and some of them speak cleartext. Use them **only** on a local throwaway cluster that is bound to `127.0.0.1` and that nobody else can reach. Never share such a cluster or install these defaults anywhere else.

You need `kind`, `helm`, `kubectl` and Docker. The test used `kindest/node:v1.37.0`.

### Create the cluster

Save this as `kind.yaml` in `C:\robotelos`, and run the commands of this part from that folder, because the file name is relative. It publishes four node ports on the loopback address only:

```yaml
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes:
  - role: control-plane
    extraPortMappings:
      - { containerPort: 30081, hostPort: 28081, listenAddress: "127.0.0.1" }
      - { containerPort: 30090, hostPort: 28090, listenAddress: "127.0.0.1" }
      - { containerPort: 30444, hostPort: 28444, listenAddress: "127.0.0.1" }
      - { containerPort: 30791, hostPort: 28791, listenAddress: "127.0.0.1" }
```

Use a separate kubeconfig file so that your own `current-context` stays as it is, and set it in every new terminal:

```powershell
Set-Location C:\robotelos
$env:KUBECONFIG = 'C:\robotelos\kubeconfig'
kind create cluster --name robotelos-trial --image kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5 --kubeconfig $env:KUBECONFIG --config kind.yaml
```

### Install the charts

Read the chart version from the snapshot: it is the version in the archive names, for example `0.0.0-dev.504+e955622`. Helm needs the `+` form here. `helm pull` prints a harmless notice and maps `+` to `_` in the file name.

Install the data chart first, then the control chart with the development fleet:

```powershell
$v = '0.0.0-dev.504+e955622'
helm install robotelos-data oci://ghcr.io/robotelos/charts/robotelos-data --version $v `
  -n robotelos-data --create-namespace --set controlPlane.inCluster=true
helm install robotelos-control oci://ghcr.io/robotelos/charts/robotelos-control --version $v `
  -n robotelos-control --create-namespace --set devFleet.enabled=true `
  --set keycloak.port=28081 --set mcp.publicURL=https://127.0.0.1:28791
```

Both releases report `deployed`. This variant has no secret you create by hand. The development fleet is named `dev` and has the class `nonprod`. The variant with your own fleet name, a credential hash and hand-made secrets was not run.

### Wait and check

Wait four to five minutes. The nodes pull the images from `ghcr.io/robotelos`, PostgreSQL and Keycloak. During that time the fleet agent logs timeouts and the MCP server pod restarts a few times until the control plane is ready. Then watch `kubectl get pods -A` until the pods run.

To check that a fleet opened a session, query the control database:

```powershell
kubectl -n robotelos-control exec robotelos-postgres-0 -- psql -X -At -U robotelos robotelos `
  -c "SELECT f.name, count(s.*) FROM fleets f LEFT JOIN fleet_observation_sessions s ON s.fleet_id=f.id GROUP BY 1"
```

The test printed `dev|1`. This shows that the fleet opened a session. It does not show that the fleet is connected at this moment, and it is not a chat test. The charts were installed without the UI, so sign-in and chat were not tested on Helm.

### Stop

```powershell
docker stop robotelos-trial-control-plane
```

This keeps the cluster. `docker start robotelos-trial-control-plane` should bring it back, but that was not tested. `kind delete cluster --name robotelos-trial --kubeconfig $env:KUBECONFIG` removes it.

### What a production install must change

Read from the chart values, not tested. A production install turns the development defaults off and supplies its own secrets:

- `database.dev=false` with `database.existingSecret`, which holds `owner-url`, `web-url`, `control-url` and `fleet-url`.
- `keycloak.dev=false` with `oidc.issuer`, `oidc.clientSecret`, `oidc.cookieSecure=true` and `oidc.redirectURL`.
- `secretStore.dev=false`, and `existingCredentialKeySecret` for the credential key.
- `webAPI.nodePortEnabled=false`.
- `controlAPI.existingTLSSecret` and `mcp.existingTLSSecret`, each with `ca.crt`.
- `fleetEndpoint.hosts`.
- `devFleet.enabled=false` and `fleets[]` with a `credentialHash` per fleet. In the data chart, your own `robotelos-fleet-ca` and `robotelos-fleet-credential` secrets, `fleet=<name>` and `controlPlane.address`.
- `platformAdmins`.

The [production notes](/docs/getting-started/production-notes/) cover what changes before a real deployment.

## Next steps

- [Quickstart](/docs/getting-started/quickstart/): start the instance with `dev up` and talk to the built-in agent.
- [Requirements](/docs/getting-started/requirements/): what each task needs on your machine.
- [Production notes](/docs/getting-started/production-notes/): what changes before you run Robotelos for real.
