---
title: "入门指南"
description: "面向新用户的引导路径：了解 Robotelos，用 robotelos 命令行工具运行它，构建应用，并学习其模型。"
weight: 2
aliases:
  - /docs/get-started/
no_list: true
---

初次接触 Robotelos？请按这四步进行。每一步只需几分钟，且后一步建立在前一步之上。

## 1. 了解 Robotelos 是什么

先读[什么是 Robotelos？](/docs/overview/what-is-robotelos/)了解概要，再读[为什么选择 Robotelos](/docs/overview/why-robotelos/)了解它要解决的问题。查看[要求与支持](/docs/getting-started/requirements/)，确认你的机器需要满足什么条件。

## 2. 用 `robotelos` 工具运行它

[快速入门](/docs/getting-started/quickstart/)会带你使用命令行工具：检查机器，用一条命令启动完整的本地实例，并在第二个终端里与智能体对话。如果已安装 Docker，大约需要五分钟。

最常用的命令：

```bash
./robotelos dev doctor        # check your machine
./robotelos dev up            # start a local instance
./robotelos-chat              # chat with it
./robotelos dev down          # stop the database when you are done
```

每条命令的说明见[命令行工具参考](/docs/reference/cli/)。

## 3. 创建你自己的智能体

[创建你的第一个智能体](/docs/getting-started/create-your-first-agent/)介绍了三种方式：在 Web 控制台中创建，在命令行中用 `robotelos apply -f` 创建，或通过 Robotelos MCP 服务器请 Claude 创建。创建智能体不需要编写程序。之后再[把它发布到生产环境](/docs/operate/ship-an-agent/)。

## 4. 学习模型

请按[概念](/docs/concepts/)中列出的顺序阅读。先读[架构](/docs/concepts/architecture/)，再读[对话](/docs/concepts/conversations/)。需要精确规则时，请查阅[规范](/docs/specification/)。在与他人共用实例之前，请先完成[生产环境注意事项](/docs/getting-started/production-notes/)中的各项检查。
