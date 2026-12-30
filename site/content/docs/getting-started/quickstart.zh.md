---
title: "快速入门"
description: "用 robotelos 命令行工具在本机运行 Robotelos，并与智能体对话。"
weight: 2
aliases:
  - /docs/get-started/quickstart/
---

本指南帮你在本机运行一个完整的 Robotelos 实例，并演示如何与它对话。你需要 Docker。步骤 1 从带签名的预发布版本下载程序，因此不需要 Go。想自己构建的话，请看下面的“从源码构建”。与内置智能体对话之后，可以[创建你自己的智能体](/docs/getting-started/create-your-first-agent/)：在控制台中、用 `robotelos apply -f`，或请 Claude 来创建。

## 步骤 1：获取工具

> **预发布版本。** 这些工具来自 `snapshot` 发布。它是开发构建，`main` 每次变更都会重新构建。它不是受支持的版本，也不适合用于生产。文件会被不另行通知地替换，所以下面的文件名只是示例：请从 `checksums.txt` 读取当前的文件名。三个压缩包合计约 150 MB。

该发布是公开的，不需要登录。先下载 `checksums.txt` 和它的签名，并在信任其他任何内容之前，用 `cosign` 校验签名。任何一项检查失败，都请停下来，不要运行这些文件。

先创建下载文件夹：

```powershell
New-Item -ItemType Directory C:\robotelos\dl -Force | Out-Null
```

```bash
mkdir -p ~/robotelos/dl
```

你需要 `cosign`：[sigstore/cosign 发布页](https://github.com/sigstore/cosign/releases)上的单个文件。下载适合你系统的文件（例如 `cosign-windows-amd64.exe`），以及同一发布中的 `cosign_checksums.txt`。把文件的 SHA-256 与其中对应的那一行比对。在 Windows 上把文件放进 `C:\robotelos\dl`，命名为 `cosign-windows-amd64.exe`；在 Linux 和 macOS 上放进 `~/robotelos/dl`，命名为 `cosign`（在后两者上还要运行 `chmod +x cosign`）。

**Windows（PowerShell）。** 这段命令会下载、检查并解压。签名或校验和不对时，它会报错并停止，此时不会解压任何文件。这些命令来自[Install from published artifacts](/docs/getting-started/install/)（英文），它们在那里已在 Windows PowerShell 5.1 中运行过。让这段命令在检查失败时停止的改动没有运行过。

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

版本行会写出快照的名称，例如 `robotelos 0.0.0-dev.504+e955622`。文件名为 `robotelos.exe` 和 `robotelos-chat.exe`，运行时写作 `.\robotelos.exe`。下面的所有命令都请在 `C:\robotelos\bin` 中运行。该代码块运行后你就在这个文件夹里。在新的 PowerShell 窗口中，请先用 `Set-Location C:\robotelos\bin` 切换过去。

**Linux 和 macOS。** 这些命令没有测试过。把 `os` 设为 `linux` 或 `darwin`，把 `arch` 设为 `amd64` 或 `arm64`。这段命令在有 `sha256sum` 时使用它，在 macOS 上使用 `shasum -a 256`。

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

这段命令在它自己的 `bash` 中运行，所以不能改变你所在 shell 的目录。请自己切换到解压后的文件夹，下面的所有命令都从那里运行，写作 `./robotelos` 和 `./robotelos-chat`：

```bash
cd ~/robotelos/bin
```

三个压缩包有意解压到同一个文件夹。`dev up` 会在 `robotelos` 旁边查找服务端程序，并拒绝版本不同的程序。

**已经运行过的内容。** 在 Windows 上，安装页面用这些下载文件运行过：下载、签名与校验和检查、使用你自己的两个 PostgreSQL 容器的 `dev up`、登录、与内置智能体聊天，以及 `dev down`。步骤 3 中默认的 `dev up`（它会启动自己的容器）、步骤 4 中的聊天，以及 `run ls -la` 的审批，没有用下载的文件运行过。在聊天提示符处输入一行没有测试过。Linux 和 macOS 也没有测试过。

## 步骤 2：检查你的机器

```bash
./robotelos dev doctor
```

该命令会检查 Docker、配置目录和 Robotelos 使用的端口，并一次性列出所有问题。如有失败项，请修复后重新运行该命令。

## 步骤 3：启动实例

```bash
./robotelos dev up
```

它会在 Docker 中启动一个 PostgreSQL 数据库，完成数据库初始化，并启动带有内置模拟智能体的网关。它还会启动登录：带有独立数据库的控制平面，以及只有一个用户 `dev` 的 Keycloak 容器。该用户的密码保存在 `~/.robotelos/dev/credentials/dev-user-password` 中；命令会打印这个路径（从不打印密码）以及从 CLI 登录的命令。`dev` 用户负责管理平台。Keycloak 每次启动都会重新创建，因此重启后请重新登录。如果只想聊天，请加上 `--no-control-plane`。请保持这个终端打开。网关监听：

- `127.0.0.1:8787`：HTTP 和 WebSocket
- `127.0.0.1:8788`：gRPC

`dev up` 只会动它自己创建的 Docker 容器和卷。如果某个同名的容器或卷属于别的东西，它会指出名字，并且不做任何改动。如果那是你在早期版本的 `dev up` 中创建的 PostgreSQL 数据卷，请用 `./robotelos dev up --adopt-database` 接管一次。这只会接管数据数据库。早期版本的控制平面数据库已经有记录，通常不需要任何操作。没有记录的控制平面卷会被拒绝，提示信息会指出它的名字：请腾出这些名字，或用 `--control-database-url-file` 给控制平面另一个 PostgreSQL。不要为了绕过拒绝而删除卷，除非你接受其中所有数据永久丢失：`docker volume rm` 会彻底删除它。

该命令还会保存一个名为 `dev` 的连接，并将其设为当前连接。请打开第二个终端，并再次切换到同一个文件夹（`cd ~/robotelos/bin`，在 Windows 上为 `Set-Location C:\robotelos\bin`），因为新终端不会保留文件夹。在那里检查连接：

```bash
./robotelos context list
```

标有 `*` 的那一行就是当前实例。

## 步骤 4：与智能体对话

在第二个终端中，使用 `dev up` 保存的开发令牌进行连接：

```bash
./robotelos-chat --transport sse --url http://127.0.0.1:8787
```

客户端会自动从 `~/.robotelos/dev/token` 读取该令牌。要使用其他令牌，请先设置：`export ROBOTELOS_TOKEN=...`（PowerShell：`$env:ROBOTELOS_TOKEN = '...'`）。

输入一条消息，模拟智能体就会回复。再输入：

```text
run ls -la
```

智能体会在运行该命令之前请求你的审批。

## 步骤 5：停止并清理

在第一个终端中按 Ctrl-C 停止网关和控制平面。PostgreSQL 容器和 Keycloak 容器会继续运行，数据库也会保留数据，因此下一次 `dev up` 会很快。如需删除这些容器：

```bash
./robotelos dev down
```

加上 `--volumes` 还会删除数据。它只删除 `dev up` 创建的卷。你接管的卷会保留，`dev down` 会打印删除它的 `docker volume rm` 命令。

## 从源码构建

想修改代码，或要在没有现成下载的系统上运行时，请自己构建这些程序。你需要 Go 1.27（`go.mod` 中固定的版本）。请从同一个提交构建全部五个程序，因为 `dev up` 会拒绝版本不同的程序：

```bash
git clone https://github.com/robotelos/robotelos.git
cd robotelos
go build -o bin/ ./cmd/robotelos ./cmd/robotelos-chat ./cmd/robotelos-migrate ./cmd/robotelos-data-plane ./cmd/robotelos-control-plane
```

这些程序并排放在 `bin/` 中。本指南的命令请在该文件夹中运行。在 Windows 上，文件名以 `.exe` 结尾。

## 后续步骤

{{< gopher pose="celebrate" >}}

- 在控制台、命令行或通过 Claude [创建你的第一个智能体](/docs/getting-started/create-your-first-agent/)。
- 用[发布智能体](/docs/operate/ship-an-agent/)把它发布到生产环境。
- 在[命令行工具参考](/docs/reference/cli/)中查看所有命令。
- 遇到问题？参见[故障排查](/docs/troubleshooting/common-problems/)。
