---
title: "快速入门"
description: "安装已发布的 Robotelos，在本地与演示智能体聊天。"
weight: 2
aliases:
  - /docs/get-started/quickstart/
---

请先启动 Docker。体验演示聊天无需账户或 API 密钥。

## 1. 安装 Robotelos

在 Linux 和 macOS 上，先安装 [Cosign](https://docs.sigstore.dev/cosign/system_config/installation/) 来验证发布包。安装脚本会一起安装 CLI、本地服务器和聊天程序。

```bash
curl -fsSLo install-robotelos.sh https://raw.githubusercontent.com/robotelos/robotelos/main/scripts/install.sh &&
sh install-robotelos.sh --snapshot
```

如有需要，请按提示把安装目录添加到 `PATH`。Windows 用户请按照[已发布二进制文件安装指南](/docs/getting-started/install/#part-a-run-the-binaries-on-windows)（英文）操作，并运行 `.exe` 文件。

## 2. 启动本地环境

```bash
robotelos dev up
```

首次启动可能需要几分钟。看到 `Try it:` 后请保持终端打开。Robotelos 会启动演示智能体、聊天服务器、本地数据库、本地登录和管理 API。终端会显示访问地址和登录说明。

## 3. 与演示智能体聊天

打开另一个终端并启动聊天。

```bash
robotelos-chat
```

输入 `Hello` 并按 Enter。演示智能体会回复 `You said: Hello`。

## 4. 关闭 Robotelos

在两个终端中按 Ctrl+C，再运行下面的命令。服务会停止，数据会保留到下次启动。

```bash
robotelos dev down
```

## 后续步骤

- [创建你的第一个智能体](/docs/getting-started/create-your-first-agent/)
- [打开控制台导览](/tour/#tour-console)
