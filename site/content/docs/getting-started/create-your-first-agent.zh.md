---
title: "创建你的第一个智能体"
description: "在 Web 控制台中、用 robotelos 命令行，或通过 Robotelos MCP 服务器用自然语言请 Claude 创建智能体。"
weight: 3
aliases:
  - /docs/build/
  - /docs/build/write-an-agent/
  - /docs/build/go-client/
  - /docs/build/examples/
  - /docs/build/examples/client-sdk/
  - /docs/build/examples/server-sdk/
  - /docs/examples/
  - /docs/examples/client-sdk/
  - /docs/examples/server-sdk/
  - /docs/guides/write-an-agent/
  - /docs/guides/go-client/
  - /docs/reference/agent-api/
---

在 Robotelos 中，智能体是一个有名字的对象，带有一份可编辑的**草稿**：它使用哪个模型、哪个提示词、哪些工具和技能，以及最多可以执行多少步。你不需要编写程序来创建它。你只需描述它，平台会保存这份描述，在你发布时把它固化为带编号的**版本**，并在 `dev` 或 `prod` 这样的**环境**中运行该版本。

有三种方式可以做到这一点。三种方式修改的是同一份内容，所以你可以从一种开始，再换另一种继续。

| 方式 | 适用场景 | 前提 |
|---|---|---|
| Web 控制台 | 想点击操作并查看现有内容 | 一个运行中的控制台和一个可登录的账户 |
| 命令行，使用 `robotelos apply -f` | 想把智能体放进 Git 和 CI | `robotelos` 命令和一个已登录的上下文 |
| 通过 MCP 服务器请 Claude 创建 | 想用自然语言说明需求 | 一个 MCP 客户端（如 Claude Code）和 Robotelos MCP 服务器 |

{{% alert title="想先看看？" color="info" %}}
看看[控制台导览](/tour/#tour-console)：从项目一路点击到健康的发布，无需安装任何东西。
{{% /alert %}}

## 先决条件 {#what-you-need-first}

智能体指向一个**模型**和一个**提示词**。如果你的账户里还没有，请先创建。它们是共享的，因此一个提示词可以供多个智能体使用。

- **模型：** 调用哪个 AI 模型，以及使用的凭据。凭据绝不会写进文件，需要单独设置，以免被提交到 Git。
- **提示词：** 智能体起始时遵循的指令。

工具（MCP 服务器）和技能是可选的。当智能体需要对某些事物执行操作时再添加。

{{% alert title="一切都是文件" color="info" %}}
一切都是用 `robotelos apply -f` 应用的文件，这样你就能审阅、存入 Git 并重复执行：智能体、版本、发布、评测、环境、模型、提示词、技能和 MCP 服务器。这些资源单独的创建和更新命令已被移除，不保留别名(`mcp-server update` 和 `mcp-server binding …` 保留)。文件按名称引用：智能体文件按名称写出模型、提示词、个性、技能和子智能体，`apply` 会把每个名称解析为当前版本并显示出来。删除提示词、模型、技能、MCP 服务器或智能体，请用 `robotelos delete KIND NAME`。
{{% /alert %}}

## 方式 1：Web 控制台 {#way-1-the-web-console}

控制台用表单带你完成所有操作。先点击浏览简短的导览，再按步骤操作。截图来自本地安装。

{{< ui-tour >}}

1. **登录。** 打开控制台，使用你的身份提供方继续。首次登录会创建一个个人账户。团队使用共享账户，称为项目，你可以创建项目或通过邀请加入。

   ![The sign-in page of the console, with one button to continue with your identity provider.](/images/create-agent/1-sign-in.png)

2. **创建或选择项目。** 顶部的项目选择器中有 *New Project*。你在下面创建的一切都属于当前选中的项目。

   ![The dialog to set up a project, with a project name field.](/images/create-agent/2-new-project.png)

3. **添加模型和提示词**，位于 *Resources* 下。对于模型，你需要选择提供方、模型 id，以及（如果提供方需要）凭据。对于提示词，给它一个名称并写下内容。提示词就是智能体起始时遵循的指令。

   ![The AI Models list with one model, its provider, model id and status.](/images/create-agent/3a-models.png)

   ![The Prompts list with the support prompt, its scope and its version.](/images/create-agent/3-prompt.png)

4. **创建智能体。** 在 *Agents* 下选择 *Create agent*。一个五步向导会依次询问身份（由小写字母、数字和连字符组成的名称、描述、范围和类别）、模型、提示词、可选的技能，最后显示审阅页。

   ![The first step of the agent wizard, with name, description, scope and category.](/images/create-agent/4-agent-identity.png)

   ![The review step before the agent is saved.](/images/create-agent/5-agent-review.png)

5. **查看你创建的内容。** 保存后，智能体会打开其 *Instructions* 页面，你可以在这里阅读和修改提示词，并在旁边的页面中添加技能和工具。控制台会连同第一个发布 v1 一起创建智能体。

   ![The agent page after creation, showing the prompt and the release v1.](/images/create-agent/6-agent-created.png)

   在 *Releases* 下，你可以看到每个发布及其状态和摘要，旁边是工作草稿。

   ![The releases of the agent, with v1 marked as current.](/images/create-agent/7-releases.png)

6. **部署它。** *Distribution* 下的 *Deployments* 显示每个智能体运行在哪里。对于新智能体，它会提示 `dev` 中尚未部署任何内容，并显示执行部署的命令。部署也是一个需要应用的文件，与命令行相同，因此控制台和命令行保持一致。发布文件见[发布智能体](/docs/operate/ship-an-agent/)。

   ![The deployment page for the dev environment, saying nothing is deployed and showing the command to apply a rollout file.](/images/create-agent/8-deploy-dev.png)

   应用发布文件后，同一页面会显示该发布已在其 Fleet 上同步且状态健康。

   ![The deployments board after the rollout, with release v1 synced and healthy in dev and production not deployed.](/images/create-agent/9-deployed-dev.png)

7. **与它对话。** *Agent Playground* 是面向已部署智能体的聊天窗口。在当前的开发安装中，它提供的智能体来自控制台的一项设置（`NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS`），而不是来自你的发布，所以新智能体不会自动出现在那里。目前若要与你的智能体对话，请像[快速入门](/docs/getting-started/quickstart/)中那样使用 `robotelos-chat`。

控制台需要一个控制平面、一个身份提供方和一个数据库。`robotelos dev up` 会在你的机器上启动这些（见[快速入门](/docs/getting-started/quickstart/)），但不会启动控制台本身。如何从仓库运行控制台，见仓库 `ui/` 目录的 README。目前还不能用一条命令完成。

## 方式 2：命令行 {#way-2-the-command-line}

命令行以文件为单位工作。你描述一个资源，应用它，再读回来：

```bash
robotelos apply -f FILE     # create or update what the file describes
robotelos get KIND [NAME]   # read it back, with its status
```

同一个文件应用两次不会产生任何变化，所以可以在 CI 中运行。

1. **连接。** 对于本地实例，`robotelos dev up` 会保存一个名为 `dev` 的连接并选中它。对于其他实例，运行 `robotelos context set NAME --api ADDR --issuer URL --login --use`，然后运行 `robotelos login` 和 `robotelos whoami`。
2. **选择账户：** `robotelos account use ID`，或在命令后加上 `--account ID`。
3. **确认已有模型和提示词。** 两者都是文件。模型请编写 `model.yaml`：

   ```yaml
   apiVersion: robotelos.io/v1
   kind: Model
   metadata:
     name: main
   spec:
     type: chat
     provider: openai
     providerModelId: gpt-4o
     authStrategy: api_key
   ```

   `type` 是必填项。文件就是完整状态，所以你省略的可选字段会被清除。文件中没有凭据的键，你也应避免把机密放进 `authConfig`。运行 `robotelos apply -f model.yaml`。它会输出 `model/main created version 1`，再次运行则输出 `model/main unchanged version 1`。然后用 `robotelos model set-credential` 设置凭据（模型 id 可在 `robotelos model list` 中找到），凭据来自环境变量或文件，绝不要通过参数传入。`contextWindow` 或 `maxOutputTokens` 必须大于等于 1；省略该键即可清除。apply 不会触碰凭据，所以之后再次 apply 凭据依然保留。接下来是提示词。编写 `prompt.yaml`：

   ```yaml
   apiVersion: robotelos.io/v1
   kind: Prompt
   metadata:
     name: support-prompt
   spec:
     type: chat
     content: You answer questions about our product, briefly and politely.
   ```

   然后运行 `robotelos apply -f prompt.yaml`。它会输出 `prompt/support-prompt created version 1`。再次运行则输出 `prompt/support-prompt unchanged version 1`。如果你编辑了文件，以文件为准：已保存的提示词会变成文件中的内容，输出行为 `prompt/support-prompt changed: was version 1 (updated_at ...), now version 2`。在 `metadata` 下添加 `scope: personal` 可得到仅自己可见的提示词；不加则新提示词与团队共享。
   如果智能体需要技能，技能同样是文件。编写 `skill.yaml`，包含 `apiVersion: robotelos.io/v1`、`kind: Skill`、`metadata.name`，并在 `spec` 下提供 `description`、`instructions` 文本，以及可选的 `tools: [{server: NAME, tool: NAME}]`。工具通过 MCP 服务器名和工具名指定，而不是 id，并且必须已同步（`robotelos mcp-server sync-tools`）；从未同步过的工具会被拒绝并给出该提示。文件就是完整状态，所以你省略的 `tools` 和 `examples` 列表以及 `features` 对象会被清除。`robotelos apply -f skill.yaml` 会输出 `skill/NAME created version 1`，没有变化时输出 `unchanged version 1`。apply 不会重命名技能，也不会在团队和个人之间移动它。

4. **描述智能体**，写在类似 `support.yaml` 的文件中：

   ```yaml
   apiVersion: robotelos.io/v1
   kind: Agent
   metadata:
     name: support
   spec:
     model: main
     prompt: support-prompt
     maxSteps: 20
   ```

   逐行来看。`apiVersion` 和 `kind` 说明这是哪种资源。`metadata.name` 是智能体的名称。在 `spec` 下，`model` 和 `prompt` 是名称；`apply` 会把每个名称解析为当前版本的 id 并保存该 id，因此智能体不会在你不知情时发生变化。也可以直接写版本 id，以固定某个确切版本。`maxSteps` 限制一轮最多可以执行多少步。未知的键会被拒绝，所以拼写错误会报错，而不是被悄悄忽略。
5. **应用它：** `robotelos apply -f support.yaml`。然后 `robotelos get agents` 和 `robotelos get draft support` 会显示已保存的内容。
6. **发布、推出并试用。** 发布是另一种文件，类型为 `AgentRelease`。把它推出到 `dev` 是类型为 `AgentRollout` 的文件。两者都在[发布智能体](/docs/operate/ship-an-agent/)中。要与结果对话，请像[快速入门](/docs/getting-started/quickstart/)中那样使用 `robotelos-chat`。

## 方式 3：请 Claude 来做 {#way-3-ask-claude}

Robotelos MCP 服务器让 Claude 这样的 MCP 客户端可以用自然语言管理你的智能体。它以你的身份行事：你在控制台中能做什么，它就能做什么，不多也不少。

**连接 Claude Code**（服务器默认监听 `127.0.0.1:8791`）：

```bash
claude mcp add --transport http robotelos http://127.0.0.1:8791/mcp
```

然后在 Claude Code 中运行 `/mcp` 并登录。登录使用你的身份提供方，因此无需粘贴令牌。客户端默认只读。只有管理员允许之后，它才能写入。

**然后说出你的需求**，例如：

> 为我们团队创建一个名为 `support-triage` 的支持智能体，使用我们的默认模型和名为 `support` 的提示词。限制为 20 步。

在幕后，Claude 会查找你的账户、模型和提示词，然后创建智能体。你可以在同一次对话中继续：

> 添加工单 MCP 服务器，但只要它的搜索工具。
>
> 给我看草稿里改了什么。
>
> 做一个可以在 dev 中试用的测试版本。
>
> 现在把它发布为一个版本。

MCP 服务器可以创建和编辑智能体、提示词、技能、模型、MCP 服务器和测试角色，也可以发布版本并为 dev 生成预览版本。它还不能把某个版本推出到某个环境，或将其晋升到生产环境。这一步请使用控制台或 `robotelos apply -f`。通过 Claude 和 Codex 的路径尚未针对所有客户端做过端到端测试，因此请预期会遇到一些粗糙之处。

## 后续步骤

- **先看看效果：** [点击浏览控制台导览](/tour/#tour-console)，无需任何设置。
- **推出并晋升：** [把智能体从草稿发布到生产环境](/docs/operate/ship-an-agent/)。
- **理解这些术语：** [智能体、版本和环境](/docs/concepts/agents-and-environments/)。
- **用模拟的人来测试：** [你的第一个场景](/docs/test/first-scenario/)。
- **查命令：** [命令行工具](/docs/reference/cli/)。
