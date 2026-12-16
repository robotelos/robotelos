---
title: "MCP"
description: "IDE 和工具宿主针对你的网关调用账户范围内的 MCP 工具。"
weight: 30
tag: "IDE"
headline: "在编辑器中同样遵循租户规则"
mascot: "tools"
cta:
  - label: "连接 Claude"
    url: "/docs/getting-started/create-your-first-agent/#way-3-ask-claude"
    primary: true
---

MCP 将编辑器和智能体宿主连接到 Robotelos，授权边界与 Console 和 CLI 相同。每次工具调用都限定在已登录的账户范围内，并由数据库强制执行。

## 适用场景

- 开发者在 Cursor、VS Code 或自定义 MCP 宿主中触发目录或管理操作。
- 你在内部平台工具上统一采用 MCP。

## 接下来阅读

- [创建你的第一个智能体](/docs/getting-started/create-your-first-agent/#way-3-ask-claude)：连接 Claude，描述你需要的智能体。
- [控制平面 API](/docs/reference/control-plane-api/)：大多数工具背后的 REST API。
