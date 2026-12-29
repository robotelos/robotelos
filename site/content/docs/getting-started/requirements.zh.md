---
title: "要求与支持"
description: "运行 Robotelos 需要什么，以及各平台上测试过什么。"
weight: 1
---

请在阅读[快速入门](/docs/getting-started/quickstart/)之前查看本页。它列出了每种使用方式的需求，并明确说明项目测试了什么、没有测试什么。

## 你需要什么

| 想要做的事 | 你需要 |
|---|---|
| 用 `robotelos dev` 运行本地实例 | 正在运行的 Docker 引擎；从源码构建时还需要 Go 1.27。`robotelos dev doctor` 会检查机器。使用已发布的二进制文件，请参阅 [Install from published artifacts](/docs/getting-started/install/)（英文） |
| 从源码构建 | `go.mod` 中固定的 Go 工具链，当前为 `go1.27.5`。`GOTOOLCHAIN` 保持默认值时，Go 1.21 或更新版本会自动下载固定的工具链 |
| 自行运行网关 | PostgreSQL、两个数据库角色（应用角色和工作进程角色）以及一个令牌文件。参见[运行网关](/docs/deploy/run-the-gateway/) |
| 安装到 Kubernetes | 引导式双集群试用需要 Docker、`kind`、`kubectl` 和 `helm`；自行安装则需要 Kubernetes 集群、OIDC 提供方和 PostgreSQL。参见 [Fleet（运行时集群）](/docs/concepts/fleets/) |
| 开发控制台或文档 | Node.js，以及本站使用的 Hugo 和 Dart Sass。参见[参与贡献](/docs/project/contributing/) |

## 端口

本地实例和网关默认使用以下端口：

| 端口 | 用途 |
|---|---|
| `8787` | HTTP：Server-Sent Events、WebSocket、`/healthz` 和 `/readyz` |
| `8788` | gRPC（设置 `ROBOTELOS_GATEWAY_GRPC_ADDR=off` 可禁用） |

## 测试范围

| 领域 | 测试环境 | 说明 |
|---|---|---|
| 构建、单元测试和集成测试 | CI 中的 Linux（Ubuntu），Go 1.27.5 | CI 矩阵中唯一的操作系统 |
| macOS 和 Windows | 维护者在使用，未纳入 CI | 快速入门给出了 Windows 命令。在这些系统上出现失败，请视为缺陷并报告 |
| PostgreSQL | 集成测试使用 17.6；`robotelos dev` 容器使用 16 | 网关需要行级安全，并在启动时检查 |
| Kubernetes | 安装和故障测试使用 `kind` 集群 | 目前还没有 Kubernetes 版本支持矩阵 |
| Agent Substrate 托管 | 尚未在真实集群上验证 | 请视为实验性功能 |

如果你的平台不在此表中，它也许能用，但没有人验证过。

## 后续步骤

- [快速入门](/docs/getting-started/quickstart/)
- 在向其他人开放实例之前，请阅读[生产环境注意事项](/docs/getting-started/production-notes/)
- 如果 `robotelos dev doctor` 报告问题，参见[故障排查](/docs/troubleshooting/common-problems/)
