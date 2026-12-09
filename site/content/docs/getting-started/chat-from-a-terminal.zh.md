---
title: "在终端中对话"
description: "启动本地环境，并通过每种传输方式在终端中与其模拟智能体对话。"
weight: 4
aliases:
  - /docs/examples/cli/
  - /docs/build/examples/cli/
---

所有命令都在仓库根目录下运行。先用 `go build` 构建一次工具，或用 `go run` 直接运行。

## 在终端中与服务器对话

启动带有模拟智能体的本地环境。它需要 Docker 来运行 PostgreSQL：

```bash
go run ./runtime/cmd/robotelos dev up
```

在第二个终端中，通过默认的传输方式 SSE 打开一个对话（客户端会读取 `dev up` 保存的令牌）：

```bash
go run ./protocol/cmd/robotelos-chat -transport sse
```

输入一条消息，模拟智能体就会回复。输入以 `run ` 开头的消息，可以看到审批流程：

```text
run ls -la
```

智能体会在“运行”该命令之前请求审批。请在客户端中回应审批；下一个示例会演示方法。

试试其他传输方式和令牌：

```bash
go run ./protocol/cmd/robotelos-chat -transport ws                      # WebSocket
go run ./protocol/cmd/robotelos-chat -transport grpc                    # gRPC
go run ./protocol/cmd/robotelos-chat -token demo-bob                    # the second demo principal
```

## 后续步骤

- 迁移 PostgreSQL 数据库，参见[数据库迁移](/docs/deploy/database-migrations/)。
- 用 Docker 运行完整的本地实例（`robotelos dev doctor`、`up`、`status` 和 `down`），请按[快速入门](/docs/getting-started/quickstart/)操作。
- 自行运行网关，包括令牌和多副本，参见[运行网关](/docs/deploy/run-the-gateway/)。
- 所有命令和参数，参见[命令行参考](/docs/reference/cli/)。
