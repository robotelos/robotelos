---
title: "快速入门"
description: "用 robotelos 命令行工具在本机运行 Robotelos，并在大约五分钟内与智能体对话。"
weight: 2
aliases:
  - /docs/get-started/quickstart/
---

本指南帮你在本机运行一个完整的 Robotelos 实例，并演示如何与它对话。你需要 Docker；从源码构建时还需要 Go 1.27。不想构建时，请参阅 [Install from published artifacts](/docs/getting-started/install/)（英文）。与内置智能体对话之后，可以[创建你自己的智能体](/docs/getting-started/create-your-first-agent/)：在控制台中、用 `robotelos apply -f`，或请 Claude 来创建。

## 步骤 1：获取工具

克隆仓库并构建这两个命令行程序：

```bash
git clone https://github.com/robotelos/robotelos.git robotelos
cd robotelos
go build -o robotelos ./cmd/robotelos
go build -o robotelos-chat ./cmd/robotelos-chat
```

在 Windows 上，文件名为 `robotelos.exe` 和 `robotelos-chat.exe`，运行时写作 `.\robotelos.exe`。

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

该命令还会保存一个名为 `dev` 的连接，并将其设为当前连接。在第二个终端中检查：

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

加上 `--volumes` 还会删除数据。

## 后续步骤

{{< gopher pose="celebrate" >}}

- 在控制台、命令行或通过 Claude [创建你的第一个智能体](/docs/getting-started/create-your-first-agent/)。
- 用[发布智能体](/docs/operate/ship-an-agent/)把它发布到生产环境。
- 在[命令行工具参考](/docs/reference/cli/)中查看所有命令。
- 遇到问题？参见[故障排查](/docs/troubleshooting/common-problems/)。
