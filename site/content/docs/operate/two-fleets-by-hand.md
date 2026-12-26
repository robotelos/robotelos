---
title: "Run two fleets by hand on one machine"
linkTitle: "Two fleets by hand"
description: "Start a control plane, a non-production fleet and a production fleet on one machine, ship an agent through both, and check that wrong connections are refused."
maturity: fleet-sync
weight: 8
---

This guide builds a small copy of the production layout on one machine, without a script that hides the steps: one control plane, one non-production fleet that serves `dev`, and one production fleet that serves `prod`. Each fleet has its own database, fleet agent and gateway. You connect them with mutual TLS, ship an agent to `dev`, promote it to `prod` with a second person's approval, chat with it on both gateways, and try connections that must fail.

You type every command yourself. Start in an empty directory and work top to bottom.

## What you get, and what it is not

- **A one-host simulation.** Everything runs on your machine. Containers of the fleets can reach the ports the lab publishes on the host, through `host.docker.internal`. This lab shows no network isolation between the fleets. A real installation puts each fleet in its own cluster.
- **Published on the host's loopback.** The control plane's plaintext API, the web port, Keycloak and every database are published on `127.0.0.1`, so other computers on your network do not reach them. Containers on the same machine do reach them through `host.docker.internal`. Of these ports, only the fleet port uses TLS.
- **Built from source.** You build the binaries from a clone of the repository. Nothing here uses a release package, a Helm chart or Kubernetes.
- **A test CA.** You create a throw-away certificate authority. Certificates last 30 days. In production you use your own PKI.
- **Lab credentials.** The passwords and keys you generate live in plain files: the passwords under `secrets/` and the private keys under `certs/` as well as `secrets/`. The `env/*.env` files for the gateways and the control plane hold database passwords. The gateway passwords and the Keycloak admin password are visible in `docker inspect`, and the Keycloak admin password is also on the `docker run` command line. Never reuse this layout for real data.
- **The Keycloak sign-in is a person's job.** The two browser sign-ins are described, and the lab's test run automated them with a script that signs in the seed users on localhost. That script is not part of this page.

This page was tested only on Windows with Docker Desktop. **Bash** blocks ran in Git Bash and the **PowerShell** block ran in PowerShell 7 (`pwsh`). Do not bind ports more widely or loosen key file permissions to make the steps work on another system.

## Prerequisites

- Go (the version in `go.mod` of the repository), Git, `openssl`, `curl`, `sed`.
- Docker, with the images `postgres:19.0-alpine`, `quay.io/keycloak/keycloak:26.8.2` and `alpine:3`. Docker Desktop provides the name `host.docker.internal` that the containers use to reach the host.
- [Ollama](https://ollama.com/) on the host at `127.0.0.1:11434`, with the model `gemma4:12b` pulled (`ollama pull gemma4:12b`). The agent calls it through its gateway. Replies from a small model are short and vary.
- Free ports: 18081 (Keycloak), 18090 (web), 18443 (fleet gRPC), 18444 (Control API), 15434, 15435 and 15436 (PostgreSQL), 18100 and 18101 (non-production gateway), 18200 and 18201 (production gateway).

## Set up the directory and the binaries

Make the lab directory, clone the source, and build. Use a short path for the lab directory: on Windows, Git stops on long paths inside the clone unless `core.longpaths` is set. Pick a short folder of your choice. It built the `main` branch at commit `e955622e707c0c589ce492933ae4f3e0a480a285`; run `git -C src rev-parse HEAD` to see which commit you built, and `git -C src checkout e955622e707c0c589ce492933ae4f3e0a480a285` before the build to get the tested one. The host binaries run the control plane and the CLI. The Linux binaries run in the containers.

```bash
# Bash
mkdir fleetlab && cd fleetlab
mkdir -p bin/linux certs env secrets run logs resources
git clone https://github.com/robotelos/robotelos src
X=""; case "$(uname -s)" in MINGW*|MSYS*) X=.exe;; esac
(cd src && for b in robotelos robotelos-chat robotelos-control-plane robotelos-migrate robotelos-fleet-agent; do
   go build -o "../bin/$b$X" ./cmd/$b; done
 for b in robotelos-fleet-agent robotelos-data-plane; do
   CGO_ENABLED=0 GOOS=linux GOARCH="$(go env GOARCH)" go build -o "../bin/linux/$b" ./cmd/$b; done)
```

Now write the helper file. Every new shell needs `source ./setup.sh` from the lab directory; it sets the variables and four small functions the later steps use. It also points the CLI at a config file inside the lab, so your own `~/.robotelos/config` stays untouched.

```bash
# Bash
cat > setup.sh <<'EOF'
LAB="$(cd "$(dirname "${BASH_SOURCE[0]}")" && (pwd -W 2>/dev/null || pwd))"
export MSYS_NO_PATHCONV=1                        # Git Bash: leave docker and openssl arguments as written
export ROBOTELOS_CONFIG="$LAB/env/cli-config"
X=""; case "$(uname -s)" in MINGW*|MSYS*) X=.exe;; esac
SRC="$LAB/src"
KC_PORT=18081; WEB_PORT=18090; FLEET_PORT=18443; API_PORT=18444; CENTRAL_PG=15434
ISSUER="http://127.0.0.1:$KC_PORT/realms/robotelos"
PG_IMAGE=postgres:19.0-alpine; KC_IMAGE=quay.io/keycloak/keycloak:26.8.2; BASE_IMAGE=alpine:3
# the fleet's ports and the environment its gateway serves
fleet_ports() { case "$1" in
  nonprod) PG=15435; HTTP=18100; GRPC=18101; ENVN=dev;;
  prod)    PG=15436; HTTP=18200; GRPC=18201; ENVN=prod;;
  *) echo "unknown fleet $1" >&2; return 2;; esac; }
# secret NAME: a random value in secrets/NAME, created once, printed without a newline
secret() { [ -s "$LAB/secrets/$1" ] || openssl rand -hex 24 > "$LAB/secrets/$1"; tr -d '\r\n' < "$LAB/secrets/$1"; }
# field NAME: first string value of "NAME" in JSON on stdin
field() { sed -n "s/.*\"$1\": *\"\([^\"]*\)\".*/\1/p" | head -1; }
rl() { "$LAB/bin/robotelos$X" "$@"; }
# the central database, as its owner
central_url() { echo "postgres://robotelos:$(secret fleetlab-central-db-owner)@127.0.0.1:$CENTRAL_PG/robotelos?sslmode=disable"; }
EOF
source ./setup.sh
```

## Create a test CA and the control plane's certificate

The control plane needs a server certificate for its fleet port, a CA that signs the fleets' client certificates, and a key that signs conversation tokens.

The CA gets its own small OpenSSL config. Some OpenSSL versions (1.1.1 among them) write `basicConstraints` twice when you add it with `-addext`, and the chain then fails to verify.

```bash
# Bash
source ./setup.sh && cd certs
openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out ca.key
printf '%s\n' "[req]" "distinguished_name=dn" "x509_extensions=v3" "prompt=no" "[dn]" "CN=fleetlab CA" "[v3]" \
  "basicConstraints=critical,CA:TRUE" "keyUsage=critical,keyCertSign,cRLSign" "subjectKeyIdentifier=hash" > ca.cnf
openssl req -x509 -new -key ca.key -sha256 -days 30 -config ca.cnf -out ca.crt

# issue FILE SUBJECT EXTENDED-KEY-USAGE SUBJECT-ALT-NAME
issue() {
  openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out "$1.key"
  openssl req -new -key "$1.key" -subj "$2" -out "$1.csr"
  printf '%s\n' "basicConstraints=critical,CA:FALSE" "keyUsage=critical,digitalSignature" "$3" "$4" > "$1.ext"
  openssl x509 -req -in "$1.csr" -CA ca.crt -CAkey ca.key -CAcreateserial -days 30 -sha256 -extfile "$1.ext" -out "$1.crt" 2>/dev/null
  openssl verify -CAfile ca.crt "$1.crt"
}
issue server "/CN=fleetlab control plane" "extendedKeyUsage=serverAuth" \
  "subjectAltName=DNS:host.docker.internal,DNS:localhost,IP:127.0.0.1"
openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out jwt.key   # signs conversation tokens
declare -f issue > issue.sh                                                       # keep the function for later shells
cd ..
```

`openssl verify` prints `server.crt: OK`.

## Start the central database and sign-in

The control plane keeps accounts, fleets and rollouts in its own PostgreSQL. Start the container, apply the control schema, and create the three logins the control plane runs as.

```bash
# Bash
source ./setup.sh
docker network create fleetlab-central
secret fleetlab-central-db-owner >/dev/null
docker run -d --name fleetlab-central-db --network fleetlab-central -p 127.0.0.1:$CENTRAL_PG:5432 \
  -v fleetlab-central-db:/var/lib/postgresql -v "$LAB/secrets/fleetlab-central-db-owner:/run/owner-password:ro" \
  -e POSTGRES_USER=robotelos -e POSTGRES_DB=robotelos -e POSTGRES_PASSWORD_FILE=/run/owner-password $PG_IMAGE
until docker exec fleetlab-central-db pg_isready -h 127.0.0.1 -U robotelos -d robotelos; do sleep 1; done

CENTRAL_URL=$(central_url)
mkdir -p secrets/roles-central
for l in svc_web svc_control svc_fleet; do secret roles-central/$l >/dev/null; done
ROBOTELOS_DATABASE_URL=$CENTRAL_URL "$LAB/bin/robotelos-migrate$X" up control
ROBOTELOS_DATABASE_URL=$CENTRAL_URL "$LAB/bin/robotelos-migrate$X" roles --password-dir secrets/roles-central --wait 60s \
  --role svc_web=robotelos_app --role svc_control=robotelos_control --role svc_fleet=robotelos_fleet
```

Start Keycloak with the development realm. The realm file in the repository lists the seed users and their passwords. Read it to sign in; this page repeats none of them.

```bash
# Bash
source ./setup.sh
docker run -d --name fleetlab-keycloak --network fleetlab-central -p 127.0.0.1:$KC_PORT:8080 \
  -e KC_BOOTSTRAP_ADMIN_USERNAME=admin -e KC_BOOTSTRAP_ADMIN_PASSWORD="$(secret keycloak-admin)" \
  -e KC_HOSTNAME="http://127.0.0.1:$KC_PORT" -v "$SRC/deploy/dev/keycloak:/opt/keycloak/data/import:ro" \
  -v fleetlab-keycloak:/opt/keycloak/data $KC_IMAGE start-dev --import-realm
until curl -fs -m 3 "$ISSUER/.well-known/openid-configuration" >/dev/null; do sleep 2; done; echo "Keycloak is up"
```

The realm file is `src/deploy/dev/keycloak/robotelos-realm.json`. It defines `admin@robotelos.ai`, `alex@example.test`, `sam@example.test` and `dev@robotelos.ai`. You use the first and the third.

## Make the first person a platform administrator

Only a platform administrator can create fleets, and nobody is one on an empty database. Two things make the first one: a row that links the Keycloak user to a Robotelos user (`dev-identity`, a development-only command) and that user's id in `ROBOTELOS_PLATFORM_ADMINS`.

The user's Keycloak subject is the `id` of `admin@robotelos.ai` in the realm file. The Robotelos user id is any UUID you choose; this page uses a made-up one.

```bash
# Bash
source ./setup.sh
ADMIN_SUB=$(grep -B1 '"username": "admin@robotelos.ai"' "$SRC/deploy/dev/keycloak/robotelos-realm.json" | field id)
ADMIN_ID=00000000-0000-4000-8000-000000000001
echo "ADMIN_SUB=$ADMIN_SUB" >> setup.sh; echo "ADMIN_ID=$ADMIN_ID" >> setup.sh
ROBOTELOS_ENVIRONMENT=development ROBOTELOS_DATABASE_URL=$(central_url) \
  "$LAB/bin/robotelos-migrate$X" dev-identity --issuer "$ISSUER" --subject "$ADMIN_SUB" \
  --user-id "$ADMIN_ID" --email admin@robotelos.ai
```

## Start the control plane

The control plane runs three roles here: `accounts` (web and sign-in), `reconciler` and `fleets` (the fleet port, with mutual TLS). Write its settings to a file, load them, and start it in the background.

`ROBOTELOS_FLEET_GRPC_CLIENT_CA_FILE` is what turns on client certificates: the fleet port then accepts only a certificate signed by that CA.

```bash
# Bash
source ./setup.sh
role_url() { echo "postgres://$2:$(tr -d '\r\n' < "$LAB/secrets/roles-$1/$2")@$3/$4?sslmode=disable"; }
[ -s secrets/credential.key ] || openssl rand -base64 32 > secrets/credential.key
mkdir -p secrets/store
cat > env/control-plane.env <<EOF
ROBOTELOS_CONTROLPLANE_ROLES=accounts,reconciler,fleets
ROBOTELOS_ENVIRONMENT=development
ROBOTELOS_WEB_HTTP_ADDR=127.0.0.1:$WEB_PORT
ROBOTELOS_WEB_DATABASE_URL=$(role_url central svc_web 127.0.0.1:$CENTRAL_PG robotelos)
ROBOTELOS_WEB_OIDC_ISSUER=$ISSUER
ROBOTELOS_WEB_OIDC_CLIENT_ID=robotelos-web
ROBOTELOS_WEB_OIDC_CLIENT_SECRET=local-only-client-secret
ROBOTELOS_WEB_OIDC_REDIRECT_URL=http://127.0.0.1:$WEB_PORT/auth/callback
ROBOTELOS_WEB_COOKIE_SECURE=false
ROBOTELOS_WEB_CREDENTIAL_KEY_FILE=$LAB/secrets/credential.key
ROBOTELOS_WEB_SECRET_STORE_DIR=$LAB/secrets/store
ROBOTELOS_WEB_PROTOCOL_JWT_KEY_FILE=$LAB/certs/jwt.key
ROBOTELOS_CONTROL_DATABASE_URL=$(role_url central svc_control 127.0.0.1:$CENTRAL_PG robotelos)
ROBOTELOS_FLEET_DATABASE_URL=$(role_url central svc_fleet 127.0.0.1:$CENTRAL_PG robotelos)
ROBOTELOS_PLATFORM_ADMINS=$ADMIN_ID
ROBOTELOS_API_GRPC_ADDR=127.0.0.1:$API_PORT
ROBOTELOS_API_OIDC_AUDIENCE=robotelos-api
ROBOTELOS_FLEET_GRPC_ADDR=127.0.0.1:$FLEET_PORT
ROBOTELOS_FLEET_GRPC_TLS_CERT_FILE=$LAB/certs/server.crt
ROBOTELOS_FLEET_GRPC_TLS_KEY_FILE=$LAB/certs/server.key
ROBOTELOS_FLEET_GRPC_CLIENT_CA_FILE=$LAB/certs/ca.crt
EOF
(set -a; . ./env/control-plane.env; set +a
 nohup "$LAB/bin/robotelos-control-plane$X" > logs/control-plane.log 2>&1 & echo $! > run/control-plane.pid)
until curl -fs -m 3 "http://127.0.0.1:$WEB_PORT/.well-known/jwks.json" >/dev/null; do sleep 1; done; echo "control plane is up"
grep -m1 '"mutualTLS":true' logs/control-plane.log
```

The last line finds the log entry for the fleet role with `"tls":true,"mutualTLS":true`. Stop the control plane later with `kill $(cat run/control-plane.pid)`. The log file is overwritten when you start it again.

The control plane refuses a plaintext connection to the fleet port and a fleet without a certificate. You test both near the end.

## Sign in as the administrator

Create a CLI context for the lab, then sign in. `login` prints an address and a code. You open the address in a browser and sign in as `admin@robotelos.ai`, with the password from the realm file. In the lab's test run this step was done by a script.

```bash
# Bash
source ./setup.sh
rl context set fleetlab-admin --api 127.0.0.1:$API_PORT --issuer "$ISSUER" --web http://127.0.0.1:$WEB_PORT --login
rl --context fleetlab-admin login
rl --context fleetlab-admin whoami
```

Add `--context fleetlab-admin` to every CLI command, or run `export ROBOTELOS_CONTEXT=fleetlab-admin` in the shell. The CLI keeps the sign-in in your operating system's credential store under the name `fleetlab-admin`. `rl --context fleetlab-admin logout` removes it.

## Create the two fleets

Creating a fleet prints its credential once. Save it straight away. The class decides what the fleet serves: `nonprod` serves `dev` and `stg`, `prod` serves `prod`.

```bash
# Bash
source ./setup.sh
for f in nonprod prod; do
  rl --context fleetlab-admin fleet create $f --class $f -o json > secrets/$f-create.json
  field id < secrets/$f-create.json > run/$f.id
  field credential < secrets/$f-create.json > secrets/$f-credential
  echo "fleet $f: $(cat run/$f.id)"
done
rl --context fleetlab-admin fleet list
```

Both fleets are listed with `CONNECTED` empty or `no`. No agent has connected yet.

## Bring up one fleet

A fleet is a database, a fleet agent that writes the releases it receives into that database, and a gateway that serves them. The agent proves itself twice: with its credential and with a client certificate whose URI names the fleet, `spiffe://robotelos.io/fleet/<fleet id>`.

First the certificate for each fleet, using the CA from earlier.

```bash
# Bash
source ./setup.sh && cd certs && source ./issue.sh
for f in nonprod prod; do
  id=$(cat ../run/$f.id)
  issue fleet-$f "/CN=fleet $f" "extendedKeyUsage=clientAuth" "subjectAltName=URI:spiffe://robotelos.io/fleet/$id"
done
cd ..
```

Then the database, agent and gateway of one fleet. The block starts a fleet named in `$f`; run it once with `f=nonprod` and once with `f=prod`. It creates a PostgreSQL container and applies the engine and data schemas. It then creates three logins: the gateway (`svc_gateway`), the gateway's worker (`svc_gateway_worker`) and the agent's release writer.

```bash
# Bash: set f=nonprod, run the block, then set f=prod and run it again
source ./setup.sh
f=nonprod; fleet_ports $f; n=fleetlab-$f; id=$(cat run/$f.id)
docker network create $n
secret $n-db-owner >/dev/null
docker run -d --name $n-db --network $n -p 127.0.0.1:$PG:5432 -v $n-db:/var/lib/postgresql \
  -v "$LAB/secrets/$n-db-owner:/run/owner-password:ro" -e POSTGRES_USER=robotelos -e POSTGRES_DB=robotelos_data \
  -e POSTGRES_PASSWORD_FILE=/run/owner-password $PG_IMAGE
until docker exec $n-db pg_isready -h 127.0.0.1 -U robotelos -d robotelos_data; do sleep 1; done
url="postgres://robotelos:$(secret $n-db-owner)@127.0.0.1:$PG/robotelos_data?sslmode=disable"
mkdir -p secrets/roles-$f
for l in svc_gateway svc_gateway_worker robotelos_release_writer_login; do secret roles-$f/$l >/dev/null; done
for chain in engine data; do ROBOTELOS_DATABASE_URL=$url "$LAB/bin/robotelos-migrate$X" up $chain; done
ROBOTELOS_DATABASE_URL=$url "$LAB/bin/robotelos-migrate$X" roles --password-dir secrets/roles-$f --wait 60s \
  --role svc_gateway=robotelos_app --role svc_gateway_worker=robotelos_worker \
  --role robotelos_release_writer_login=robotelos_release_writer
```

Now the agent and gateway settings, and the two containers. The gateway serves one environment (`ROBOTELOS_GATEWAY_ENVIRONMENT`), and it accepts only conversation tokens issued for that environment of this fleet.

```bash
# Bash: set f=nonprod, run the block, then set f=prod and run it again
source ./setup.sh
f=nonprod; fleet_ports $f; n=fleetlab-$f; id=$(cat run/$f.id)
role_url() { echo "postgres://$2:$(tr -d '\r\n' < "$LAB/secrets/roles-$1/$2")@$3/$4?sslmode=disable"; }
db=$n-db:5432
role_url $f robotelos_release_writer_login $db robotelos_data > secrets/$f-writer-url
cat > env/$f-agent.env <<EOF
ROBOTELOS_FLEET_ADDR=host.docker.internal:$FLEET_PORT
ROBOTELOS_FLEET_CA_FILE=/etc/robotelos/ca.crt
ROBOTELOS_FLEET_CERT_FILE=/etc/robotelos/fleet.crt
ROBOTELOS_FLEET_KEY_FILE=/etc/robotelos/fleet.key
ROBOTELOS_FLEET_CREDENTIAL_FILE=/etc/robotelos/credential
ROBOTELOS_FLEET_DATA_DATABASE_URL_FILE=/etc/robotelos/writer-url
ROBOTELOS_FLEET_CACHE_DIR=/var/lib/robotelos/cache
ROBOTELOS_FLEET_PROJECT_POOLS=false
EOF
cat > env/$f-gateway.env <<EOF
ROBOTELOS_DATAPLANE_ROLES=gateway
ROBOTELOS_GATEWAY_AGENT=goal
ROBOTELOS_GATEWAY_DATABASE_URL=$(role_url $f svc_gateway $db robotelos_data)
ROBOTELOS_GATEWAY_WORKER_DATABASE_URL=$(role_url $f svc_gateway_worker $db robotelos_data)
ROBOTELOS_GATEWAY_DATA_URL=$(role_url $f svc_gateway $db robotelos_data)
ROBOTELOS_GATEWAY_ENVIRONMENT=$ENVN
ROBOTELOS_GATEWAY_FLEET_ID=$id
ROBOTELOS_GATEWAY_JWT_JWKS_URL=http://host.docker.internal:$WEB_PORT/.well-known/jwks.json
ROBOTELOS_GATEWAY_JWT_ISSUER=robotelos-web
ROBOTELOS_GATEWAY_JWT_AUDIENCE=robotelos-gateway
ROBOTELOS_MODELS_OLLAMA_URL=http://host.docker.internal:11434
ROBOTELOS_MODELS_INTERPRETER=gemma4:12b
ROBOTELOS_MODELS_NARRATOR=gemma4:12b
EOF
# the agent runs as a non-root user and needs a writable cache volume
docker run --rm --network none -v $n-agent:/state $BASE_IMAGE sh -c 'mkdir -p /state/cache && chown -R 65532:65532 /state'
docker run -d --name $n-agent --network $n --user 65532:65532 --read-only --env-file env/$f-agent.env \
  -v "$LAB/bin/linux/robotelos-fleet-agent:/app/robotelos-fleet-agent:ro" -v "$LAB/certs/ca.crt:/etc/robotelos/ca.crt:ro" \
  -v "$LAB/certs/fleet-$f.crt:/etc/robotelos/fleet.crt:ro" -v "$LAB/certs/fleet-$f.key:/etc/robotelos/fleet.key:ro" \
  -v "$LAB/secrets/$f-credential:/etc/robotelos/credential:ro" -v "$LAB/secrets/$f-writer-url:/etc/robotelos/writer-url:ro" \
  -v $n-agent:/var/lib/robotelos $BASE_IMAGE /app/robotelos-fleet-agent
docker run -d --name $n-gateway --network $n --user 65532:65532 --read-only --env-file env/$f-gateway.env \
  -p 127.0.0.1:$HTTP:8787 -p 127.0.0.1:$GRPC:8788 \
  -v "$LAB/bin/linux/robotelos-data-plane:/app/robotelos-data-plane:ro" $BASE_IMAGE /app/robotelos-data-plane
until curl -fs -m 3 http://127.0.0.1:$HTTP/readyz >/dev/null; do sleep 1; done; echo "gateway $f ($ENVN) is ready"
```

After both fleets are up, list them.

```bash
# Bash
source ./setup.sh
rl --context fleetlab-admin fleet list
```

Both fleets show `active` and `CONNECTED yes`. The `AGENT` column says `fleet-agent` and the pools say `0/0`; that is normal here because the agents run with `ROBOTELOS_FLEET_PROJECT_POOLS=false`. The agent writes no "connected" line to its log, so `fleet list` is the check. The gateway logs `Genkit initialized env=prod` in both fleets; that line is not the gateway's environment setting.

## Create an account, a second person and the grants

Agents belong to an account. Create one for the lab, let both fleets serve it, make it your active account, and invite a second person. The second person matters later: nobody may approve their own promotion.

```bash
# Bash
source ./setup.sh
rl --context fleetlab-admin account create fleetlab-team --kind members -o json | field id > run/team.id
TEAM=$(cat run/team.id)
for f in nonprod prod; do rl --context fleetlab-admin fleet grant "$(cat run/$f.id)" "$TEAM"; done
rl --context fleetlab-admin account use "$TEAM"
rl --context fleetlab-admin account invite "$TEAM" --email sam@example.test --role maintainer -o json > secrets/sam-invite.json
field token < secrets/sam-invite.json > secrets/sam-invite-token
```

Sign in as `sam@example.test` in a second context (the password is in the realm file, and in the test run a script did it), then accept the invitation.

```bash
# Bash
source ./setup.sh
rl context set fleetlab-sam --api 127.0.0.1:$API_PORT --issuer "$ISSUER" --web http://127.0.0.1:$WEB_PORT --login
rl --context fleetlab-sam login
rl --context fleetlab-sam invitation accept "$(cat secrets/sam-invite-token)"
rl --context fleetlab-sam account list
```

The accept command says Sam joined `fleetlab-team` as `maintainer`.

## Create an agent and ship it to dev

Declare a prompt, a model on the local Ollama and an agent, then cut a release. A release freezes the agent's current versions of everything it uses. A rollout puts one version into one environment; `dev` is served by the non-production fleet.

```bash
# Bash
source ./setup.sh
cat > resources/base.yaml <<'EOF'
apiVersion: robotelos.io/v1
kind: Prompt
metadata:
  name: fleetlab-prompt
spec:
  type: chat
  content: You are a helpful assistant. Answer briefly in one or two sentences.
---
apiVersion: robotelos.io/v1
kind: Model
metadata:
  name: fleetlab-model
spec:
  type: chat
  provider: ollama
  providerModelId: gemma4:12b
  authStrategy: none
---
apiVersion: robotelos.io/v1
kind: Agent
metadata:
  name: fleetlab-agent
spec:
  model: fleetlab-model
  prompt: fleetlab-prompt
  maxSteps: 5
EOF
cat > resources/release.yaml <<'EOF'
apiVersion: robotelos.io/v1
kind: AgentRelease
metadata:
  agent: fleetlab-agent
EOF
cat > resources/rollout-dev.yaml <<'EOF'
apiVersion: robotelos.io/v1
kind: AgentRollout
metadata:
  agent: fleetlab-agent
  environment: dev
spec:
  version: 1
EOF
rl --context fleetlab-admin apply -f resources/base.yaml
rl --context fleetlab-admin apply -f resources/release.yaml
rl --context fleetlab-admin get releases fleetlab-agent
rl --context fleetlab-admin apply -f resources/rollout-dev.yaml
sleep 8
rl --context fleetlab-admin get rollout fleetlab-agent/dev
rl --context fleetlab-admin get agent fleetlab-agent -o json | field id > run/agent.id
```

The release is version 1. The dev rollout reaches `Ready` within seconds, because the non-production agent receives it and writes it to its database.

## Chat with the dev agent

Chatting needs a conversation token for the gateway you talk to. Ask for one for `dev`. It lasts five minutes, and it names the environment and the fleet, so the production gateway refuses it. `robotelos-chat` reads the token from `ROBOTELOS_TOKEN`, so check that it is not empty: with an empty value the tool would fall back to your own sign-in file.

`robotelos-chat` sends one line per call and ends when its input ends, so the pipe must stay open while the reply arrives. In **Bash**:

```bash
# Bash
source ./setup.sh
export ROBOTELOS_TOKEN=$(rl --context fleetlab-admin account conversation-token "$(cat run/team.id)" --environment dev -o json | field accessToken)
[ -n "$ROBOTELOS_TOKEN" ] || echo "token is empty: stop"
{ sleep 2; echo "Say hello in five words."; sleep 20; } | \
  "$LAB/bin/robotelos-chat$X" --url http://127.0.0.1:18100 --agent "$(cat run/agent.id)"
unset ROBOTELOS_TOKEN
```

The same in **PowerShell 7**. Run it from the lab directory. Windows PowerShell 5.1 printed only the first line of the chat in the lab, so use `pwsh`:

```powershell
# PowerShell 7
$Lab = (Get-Location).Path
$env:ROBOTELOS_CONFIG = "$Lab\env\cli-config"
$team = (Get-Content run/team.id).Trim(); $agent = (Get-Content run/agent.id).Trim()
$env:ROBOTELOS_TOKEN = (& "$Lab\bin\robotelos.exe" --context fleetlab-admin account conversation-token $team --environment dev -o json | ConvertFrom-Json).accessToken
if (-not $env:ROBOTELOS_TOKEN) { throw 'token is empty' }
& { Start-Sleep 2; 'Say hello in five words.'; Start-Sleep 20 } | & "$Lab\bin\robotelos-chat.exe" --url http://127.0.0.1:18100 --agent $agent
Remove-Item Env:ROBOTELOS_TOKEN
```

The output starts with `conversation conv_...`, then a line for your message and a line for the agent's reply. The very first chat can print no reply: Ollama needs more than 20 seconds to load the model into memory, and the pipe closes first. Run the command again; the second reply comes in a few seconds.

## Record an evaluation

A production promotion needs evidence from `dev`. Here you record that result yourself. This **records a result by hand: no evaluation runs**. In a real project an evaluation run produces it.

```bash
# Bash
source ./setup.sh
cat > resources/evaluation-dev.yaml <<'EOF'
apiVersion: robotelos.io/v1
kind: Evaluation
spec:
  agent: fleetlab-agent
  version: 1
  environment: dev
  name: regression
  passed: true
EOF
rl --context fleetlab-admin apply -f resources/evaluation-dev.yaml
```

## Promote to prod, approve, and chat

Ask for version 1 in `prod`. The rollout waits for an approval, because production changes only with a second person's yes.

```bash
# Bash
source ./setup.sh
cat > resources/rollout-prod.yaml <<'EOF'
apiVersion: robotelos.io/v1
kind: AgentRollout
metadata:
  agent: fleetlab-agent
  environment: prod
spec:
  version: 1
EOF
rl --context fleetlab-admin apply -f resources/rollout-prod.yaml
rl --context fleetlab-admin get rollouts fleetlab-agent
rl --context fleetlab-admin get rollout fleetlab-agent/prod -o json | field pendingPromotion > run/promotion.id
PROMO=$(cat run/promotion.id); echo "promotion $PROMO"
```

The promotion is `awaiting_approval`. The person who asked cannot approve it. Try, then approve as Sam.

```bash
# Bash
source ./setup.sh
PROMO=$(cat run/promotion.id); TEAM=$(cat run/team.id)
rl --context fleetlab-admin approve promotion "$PROMO" --comment "self approval"
rl --context fleetlab-sam approve promotion "$PROMO" --account "$TEAM" --comment "checked the dev results"
sleep 10
rl --context fleetlab-admin get rollout fleetlab-agent/prod
```

The first command fails with `PermissionDenied`: the requester cannot approve their own promotion. The second succeeds, and the rollout becomes `Ready` on the production fleet. Chat with the production gateway with a token for `prod`:

```bash
# Bash
source ./setup.sh
export ROBOTELOS_TOKEN=$(rl --context fleetlab-admin account conversation-token "$(cat run/team.id)" --environment prod -o json | field accessToken)
[ -n "$ROBOTELOS_TOKEN" ] || echo "token is empty: stop"
{ sleep 2; echo "Say hello in five words."; sleep 20; } | \
  "$LAB/bin/robotelos-chat$X" --url http://127.0.0.1:18200 --agent "$(cat run/agent.id)"
unset ROBOTELOS_TOKEN
```

Each conversation is stored by the gateway that served it. After one chat on each gateway, the dev conversation exists in the non-production database and not in the production one, and the other way round. Count the conversations in each fleet's database:

```bash
# Bash
for n in nonprod prod; do
  echo "$n: $(docker exec fleetlab-$n-db psql -U robotelos -d robotelos_data -Atc 'select count(*) from robotelos_conversations')"
done
```

The numbers equal the chats you started on each gateway (each run of the chat command starts one conversation, including a run that printed no reply).
## Check that wrong connections are refused

A fleet connection must come from the right certificate, the right CA, the right credential and over TLS. These probes start a second fleet agent on the host for 12 seconds, with its own empty cache directory, so no fleet's database is touched. Read the agent's output below and count the files in the cache. A working connection leaves one file in the cache, a refused one leaves none.

```bash
# Bash
source ./setup.sh
# probe NAME CREDENTIAL-FILE [CERT KEY]: a host fleet agent for 12 seconds
probe() {
  p="$LAB/run/probe-$1"; rm -rf "$p"; mkdir -p "$p/cache" "$p/releases"
  ( export ROBOTELOS_FLEET_ADDR=127.0.0.1:$FLEET_PORT ROBOTELOS_FLEET_CA_FILE="$LAB/certs/ca.crt" \
      ROBOTELOS_FLEET_CREDENTIAL_FILE="$2" ROBOTELOS_FLEET_CACHE_DIR="$p/cache" \
      ROBOTELOS_FLEET_RELEASE_DIR="$p/releases" ROBOTELOS_FLEET_PROJECT_POOLS=false
    if [ $# -ge 4 ]; then export ROBOTELOS_FLEET_CERT_FILE="$3" ROBOTELOS_FLEET_KEY_FILE="$4"; fi
    timeout 12 "$LAB/bin/robotelos-fleet-agent$X" > "$LAB/logs/probe-$1.log" 2>&1 || true )
  cut -c1-420 "$LAB/logs/probe-$1.log"; echo "cache files: $(find "$p/cache" -type f | wc -l)"
}
declare -f probe > probe.sh                         # keep the function for later shells
echo "--- control: right certificate, right credential"
probe ok secrets/nonprod-credential certs/fleet-nonprod.crt certs/fleet-nonprod.key
echo "--- no client certificate"
probe nocert secrets/nonprod-credential
echo "--- certificate of the other fleet with this fleet's credential"
probe swap secrets/prod-credential certs/fleet-nonprod.crt certs/fleet-nonprod.key
```

Expect no warning and one cache file for the control. Without a certificate the log says `certificate required` and there are no cache files. On Windows the first attempts can read `wsasend: An established connection was aborted` before the clear message. With the nonprod certificate and the prod credential it says the client certificate belongs to another fleet than the credential.

Now a certificate from a CA the control plane does not trust, with the right fleet name in it, and a plaintext attempt.

```bash
# Bash
source ./setup.sh && source ./probe.sh && mkdir -p certs-foreign && cd certs-foreign
id=$(cat ../run/nonprod.id)
openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out fca.key
printf '%s\n' "[req]" "distinguished_name=dn" "x509_extensions=v3" "prompt=no" "[dn]" "CN=foreign CA" "[v3]" \
  "basicConstraints=critical,CA:TRUE" "keyUsage=critical,keyCertSign,cRLSign" "subjectKeyIdentifier=hash" > fca.cnf
openssl req -x509 -new -key fca.key -sha256 -days 30 -config fca.cnf -out fca.crt
openssl genpkey -algorithm EC -pkeyopt ec_paramgen_curve:P-256 -out f.key
openssl req -new -key f.key -subj "/CN=fleet nonprod" -out f.csr
printf '%s\n' "basicConstraints=critical,CA:FALSE" "keyUsage=critical,digitalSignature" "extendedKeyUsage=clientAuth" \
  "subjectAltName=URI:spiffe://robotelos.io/fleet/$id" > f.ext
openssl x509 -req -in f.csr -CA fca.crt -CAkey fca.key -CAcreateserial -days 30 -sha256 -extfile f.ext -out f.crt 2>/dev/null
cd ..
echo "--- certificate from a foreign CA"
probe foreign secrets/nonprod-credential certs-foreign/f.crt certs-foreign/f.key
echo "--- plaintext"
p="$LAB/run/probe-plain"; rm -rf "$p"; mkdir -p "$p/cache" "$p/releases"
env -u ROBOTELOS_FLEET_CA_FILE -u ROBOTELOS_FLEET_CERT_FILE -u ROBOTELOS_FLEET_KEY_FILE \
  ROBOTELOS_FLEET_INSECURE=true ROBOTELOS_FLEET_ADDR=127.0.0.1:$FLEET_PORT \
  ROBOTELOS_FLEET_CREDENTIAL_FILE="$LAB/secrets/nonprod-credential" ROBOTELOS_FLEET_CACHE_DIR="$p/cache" \
  ROBOTELOS_FLEET_RELEASE_DIR="$p/releases" ROBOTELOS_FLEET_PROJECT_POOLS=false \
  timeout 12 "$LAB/bin/robotelos-fleet-agent$X" > "$LAB/logs/probe-plain.log" 2>&1 || true
cut -c1-330 "$LAB/logs/probe-plain.log"; echo "cache files: $(find "$p/cache" -type f | wc -l)"
```

The foreign certificate gives `tls: unknown certificate authority` (on Windows after the same `wsasend` lines as above). The plaintext attempt gives `error reading server preface: EOF`. Neither leaves a cache file. The plaintext probe is not compared with a plaintext server, because there is none: the control for it is the TLS probes above.

Last, the gateways. A conversation token for `dev` does not open the production gateway, and a `prod` token does not open the development one:

```bash
# Bash
source ./setup.sh
# a dev token on the production gateway
export ROBOTELOS_TOKEN=$(rl --context fleetlab-admin account conversation-token "$(cat run/team.id)" --environment dev -o json | field accessToken)
[ -n "$ROBOTELOS_TOKEN" ] || echo "token is empty: stop"
{ sleep 2; echo "Hello"; sleep 5; } | "$LAB/bin/robotelos-chat$X" --url http://127.0.0.1:18200 --agent "$(cat run/agent.id)"
# a prod token on the development gateway
export ROBOTELOS_TOKEN=$(rl --context fleetlab-admin account conversation-token "$(cat run/team.id)" --environment prod -o json | field accessToken)
[ -n "$ROBOTELOS_TOKEN" ] || echo "token is empty: stop"
{ sleep 2; echo "Hello"; sleep 5; } | "$LAB/bin/robotelos-chat$X" --url http://127.0.0.1:18100 --agent "$(cat run/agent.id)"
unset ROBOTELOS_TOKEN
```

Both chats end with `open stream: 401 Unauthorized`.

## Rotate a fleet's credential

If you lose a fleet's credential, rotate it. A rotation prints a new credential once. Write it over the file, restart the agent so it reads the file again, and check the fleet.

```bash
# Bash
source ./setup.sh
rl --context fleetlab-admin fleet rotate-credential "$(cat run/prod.id)" -o json > secrets/prod-rotate.json
field credential < secrets/prod-rotate.json > secrets/prod-credential
docker restart fleetlab-prod-agent
sleep 15
rl --context fleetlab-admin fleet list
```

The production fleet shows `CONNECTED yes` again.

## Stop

Stop the processes and containers you started. This keeps the volumes, so you can start the containers again with `docker start`. The control plane keeps its state in the central database and in `secrets/store`.

```bash
# Bash
source ./setup.sh
kill "$(cat run/control-plane.pid)"
docker stop fleetlab-prod-gateway fleetlab-prod-agent fleetlab-prod-db fleetlab-nonprod-gateway \
  fleetlab-nonprod-agent fleetlab-nonprod-db fleetlab-keycloak fleetlab-central-db
```

To delete everything instead, remove the containers (`docker rm`), the volumes `fleetlab-central-db`, `fleetlab-keycloak`, `fleetlab-{nonprod,prod}-db` and `fleetlab-{nonprod,prod}-agent` (`docker volume rm`), the networks `fleetlab-central`, `fleetlab-nonprod` and `fleetlab-prod`, and the lab directory. Run `rl --context fleetlab-admin logout` and the same for `fleetlab-sam` first, to remove the sign-ins from your credential store.

## What this guide did not show

- The two browser sign-ins by a person.
- The `stg` environment: the non-production gateway here serves `dev` only, and there is no `stg` gateway.
- A second chat turn in one conversation.
- The image downloads. The test run had the three images already and started the containers with `--pull never`.
- The PowerShell chat block was run from a script file with `pwsh`, not typed into an interactive session.
- Linux and macOS. Nothing here ran on them.
- The CA block (certificate authority and server certificate) was not run again after its last edit.
- Network isolation between the fleets. A TCP connect (no data sent) from inside each fleet's agent container to `host.docker.internal` succeeded on these ports: the other fleet's gateway (HTTP and gRPC) and database, the central PostgreSQL, the fleet port and the web port. A closed port was refused. Keycloak and the Control API port are published the same way and are likely reachable too, but this was not tested. Logging in to those databases from a container was not tested.

## Next steps

- [Operate fleets](/docs/operate/operate-fleets/)
- [Transports](/docs/concepts/fleets/transports/)
- [Release gradually](/docs/operate/release-gradually/)
