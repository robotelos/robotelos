---
title: "生产环境注意事项"
description: "在向其他人开放网关或控制平面之前需要逐项完成的检查清单，以及哪些功能尚未就绪。"
weight: 5
---

快速入门让实例在你的机器上运行起来。在其他人依赖某个实例之前，请逐项完成这份清单。每一项都说明了原因和详细信息所在位置。

> **预发布软件。** Robotelos 还不是成品。本页列出需要配置的内容以及仍处于实验阶段的部分，并不代表某个安装已经可以承载关键工作负载。

## 数据库

- **使用 PostgreSQL 17**，即集成测试所用的版本。`robotelos dev` 容器使用 16，仅用于开发。
- **以数据库所有者身份执行迁移**，而不是使用网关的角色。参见[数据库迁移](/docs/deploy/database-migrations/)。
- **为两个角色设置真正的密码。** 迁移创建 `robotelos_app` 和 `robotelos_worker` 时不带密码。
- **保持 `ROBOTELOS_GATEWAY_ALLOW_UNSAFE_DATABASE_ROLE` 为 `false`。** 如果应用角色可以绕过行级安全，网关会拒绝启动，而这项检查正是各账户之间保持隔离的保障。
- **不要修改已应用的迁移。** 工具会报告它已被更改并拒绝继续。

## 访问

- **在每个绑定前加上 TLS。** 协议本身不加密，否则 Bearer 令牌会在网络上明文可见。在发现文档中使用 `https://` 和 `wss://`。参见[安全](/docs/operate/security/)。
- **使用足够长的随机令牌**，以只读方式挂载，并放在版本控制之外。静态令牌文件适合开发和小型安装。
- **将 `ROBOTELOS_GATEWAY_ALLOWED_ORIGINS`** 设置为你的 Web 应用的源。若留空，则不允许来自其他源的浏览器 WebSocket 连接。
- **保持限制开启。** 每个主体的连接数、订阅数和命令数都有默认限制。请通过[网关配置](/docs/reference/gateway-configuration/)调整，而不是移除限制。

## 运行

- **运行多个副本。** 副本共享数据库，并在租约（`ROBOTELOS_GATEWAY_TURN_LEASE`，默认 30 秒）下认领智能体轮次。失败三次的轮次会以失败结束。
- **从负载均衡器或编排系统检查 `/healthz` 和 `/readyz`。**
- **用标准的 `OTEL_*` 变量把遥测数据发送到采集器。** 不设置这些变量就不会发送任何数据。参见[可观测性](/docs/operate/observability/)。

## 发布

- **保持生产环境受控。** 生产环境只能通过经批准的晋升来变更，且任何人都不能批准自己的请求。当一位审阅者不够时，把 `minApprovals` 提高到 2。参见[权限](/docs/reference/permissions/)。
- **用 `Environment` 文件启用预发环境**，这样生产环境只接受已在预发环境通过的版本。
- **用金丝雀或蓝绿发布逐步推出。** 参见[逐步发布版本](/docs/operate/release-gradually/)。

## Fleet 与边缘

- **把控制平面和 Fleet 的数据平面作为两个发行版安装在两个命名空间中。** Fleet 所在的集群不需要控制平面。参见[安装 Chart 说明](https://github.com/robotelos/robotelos/blob/main/deploy/helm/README.md)。
- **把 Fleet 凭据当作机密对待。** 它只存在于 Fleet 所在的集群中。控制平面只保存它的 SHA-256，不保存其他内容。
- **当链路经过你无法控制的网络时，启用双向 TLS。** 参见 [Fleet 同步的工作原理](/docs/concepts/fleets/how-it-works/)。
- **Fleet 只能运行在 Kubernetes 上。**

## 尚未就绪的部分

| 领域 | 状态 |
|---|---|
| 通过你的 OIDC 提供方登录 | 实验性。静态令牌文件是稳定的接入方式 |
| 目标编排、模型访问、Fleet 同步、语音 | 实验性 |
| Agent Substrate 托管 | 尚未在真实集群上验证 |
| 由网关提供已发布的版本 | 计划中 |

完整列表见[目前能做什么](/docs/overview/status/)和[路线图](/docs/project/roadmap/)。

## 后续步骤

- [安全](/docs/operate/security/)
- [故障排查](/docs/troubleshooting/common-problems/)
- [支持](/docs/troubleshooting/support/)
