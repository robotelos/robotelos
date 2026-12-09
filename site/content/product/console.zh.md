---
title: "Console"
description: "浏览器中的工作区，用于管理账户、智能体、目录和设置，通过你的 OIDC 提供方登录。"
weight: 10
tag: "自托管"
headline: "在你掌控的基础设施上运行工作区"
mascot: "console"
cta:
  - label: "快速入门"
    url: "/docs/getting-started/quickstart/"
    primary: true
  - label: "架构"
    url: "/docs/concepts/architecture/"
---

Console 是控制平面的运维界面：账户、成员、智能体目录、发布版本和个人资料流程。它使用与 CLI 和 MCP 服务器相同的 API，没有单独的管理 API。

## 适用场景

- 你在浏览器中日常管理智能体和发布。
- 团队需要通过你的 IdP 进行 OIDC 登录。
- 你希望与基于 Control API 的脚本化操作保持一致。

## 运行位置

在你的笔记本电脑或集群上，连接你自己运维的网关。目前的开源路径中没有必需的托管版 Console 商品。

## 接下来阅读

- [快速入门](/docs/getting-started/quickstart/)：在本地运行网关和 Console。
- [权限](/docs/reference/permissions/)：账户角色及各自的权限。
