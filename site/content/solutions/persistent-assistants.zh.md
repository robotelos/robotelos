---
title: "持久 AI 助手"
description: "能同时追求多个目标、收集信息、请求审批，并跨设备持续工作的助手。"
weight: 1
type: solutions
params:
  tag: "持久 AI 助手"
  headline: "即使你离开，也会继续工作的助手。"
  mascot: "approve"
  card: "对话结束后仍在继续推进的目标。"
  illustration: "story-persistent-assistant"
  alt: "一位个人助手跨会话、跨设备同时推进多个目标"
problem:
  title: "大多数助手在你离开时就停了"
  paragraphs:
    - "聊天助手在你盯着看的时候回答得很好。但如果让它订一张桌子、叫一辆出租车，并在订位确认后通知朋友，这项工作就会比对话活得更久：回复姗姗来迟，某个服务不再响应，而你已经关掉了标签页。"
    - "等你回来时，你期望得到一份说明：发生了什么，还有什么在等待，哪些决定需要你来做。聊天记录无法告诉你，餐厅到底有没有订下这张桌子。"
scenario:
  title: "在一次对话中安排好一个晚上"
  steps:
    - who: "你，在笔记本电脑上"
      text: "要求在车站附近订一张晚上7点的两人桌，叫一辆出租车过去，并在订位确认后给 Maria 发条消息。助手现在手上有三个目标。"
    - who: "助手"
      text: "预订出租车，这只需要一个地址。暂缓给 Maria 的消息，因为把一张未确认的桌子告诉她，等于把猜测当作事实传了出去。"
    - who: "你，在手机上"
      text: "分别批准餐厅的方案和出租车费用。批准其中一个，并不意味着批准另一个。"
    - who: "平台"
      text: "餐厅的回复丢失了。这张桌子保持为未知而不是失败，所以在第一张桌子可能已经存在的情况下，不会再订第二张。"
    - who: "你，一小时后"
      text: "在任何设备上询问进展。出租车已确认并附有运营方的回执，订位正在核实，给 Maria 的消息仍在暂缓。"
fit:
  yes:
    - "用户关闭标签页后工作仍在继续，并且他们回来时期望看到一份报告。"
    - "一个助手同时追求多个相互依赖的目标，比如订位、出租车和一条消息。"
    - "用户在一台设备上开始，在另一台设备上批准。"
  no:
    - "助手只在单次会话内回答问题，从不对外部世界采取行动。"
capabilities:
  - name: "各自拥有状态的目标"
    text: "每个请求都是一个目标，可以独立于其他目标进行等待、继续或放弃。"
    maturity: goal-orchestration
  - name: "独立执行"
    text: "工作由 worker 认领并记录在平台中，所以关闭所有客户端也不会让任何事情停下来。"
    maturity: durable-engine
  - name: "与确切条款绑定的审批"
    text: "回答只适用于你所看到的那个方案，并且只有第一个有效的回答才算数。"
    maturity: approvals
  - name: "所有设备，同一状态"
    text: "笔记本电脑、手机和终端跟随同一条有序的流，并从各自的游标恢复。"
    maturity: multi-client
architecture:
  text: "网关提供对话服务；引擎认领每个目标的运行，在派发前记录每一次操作，并通过询问提供方来确认丢失的回复。客户端只是这一状态的投影。"
  links:
    - { label: "执行模型", url: "docs/concepts/execution-model/" }
    - { label: "目标与规划", url: "docs/concepts/goals-and-planning/" }
    - { label: "多客户端", url: "docs/concepts/multi-client/" }
next:
  label: "运行快速入门"
  url: "docs/getting-started/quickstart/"
  text: "启动一个本地实例，大约五分钟就能看到审批的实际运作。"
related: [customer-service, agentic-automation]
---
