---
title: "语音 AI 与电信"
description: "在结构化工作之上实现自然的语音交互，工作在通话结束后仍会继续。"
weight: 3
type: solutions
params:
  tag: "语音 AI 与电信"
  headline: "实时对话，长时智能。"
  mascot: "voice"
  card: "前端是低延迟语音，背后是持久的工作。"
  illustration: "story-voice-multimodal"
  alt: "一通语音电话，配有同步的可视界面，背后是持久的工作"
problem:
  title: "通话很短，它引发的工作却不短"
  paragraphs:
    - "语音需要在数百毫秒内给出回应。而预订、退款和诊断需要数分钟甚至数天，并且依赖的服务可能在来电者挂断之前都不会响应。"
    - "把两者放在同一条路径上会被迫做出糟糕的取舍：要么每一句话都要等待一次数据库写入，要么工作随着通话一起消失。"
scenario:
  title: "一通开启工作的电话，之后可以随时查看"
  steps:
    - who: "来电者"
      text: "在和朋友聊天时请求订一张桌子。智能体从闲聊中识别出这个请求并加以确认。"
    - who: "语音路径"
      text: "以各自短暂有效的规则流式传输进度和在线状态。热路径不会在每一步都持久化写入。"
    - who: "通话界面"
      text: "显示餐厅选项和一个“批准”按钮，并与智能体所说的内容保持同步。"
    - who: "通话结束后"
      text: "已接受的目标继续运行。来电者回拨时，智能体会汇报哪些已确认，哪些仍在等待。"
fit:
  yes:
    - "语音回答必须在数百毫秒内送达，而它们引发的工作需要数分钟或数天。"
    - "来电者可能回拨，并期望得到一份状态报告。"
    - "通话界面或移动应用应当展示智能体所说的内容。"
  no:
    - "你需要电信运营商。Robotelos 通过 LiveKit 语音网关接入通话，并不提供电话网络。"
capabilities:
  - name: "热路径与持久路径分离"
    text: "临时的进度和在线状态遵循各自短暂有效的规则，与已接受且持久化的变更相互分开。"
    maturity: conversation-protocol
  - name: "语音网关"
    text: "基于 LiveKit 的网关作为客户端加入对话。"
    maturity: voice
  - name: "通话之后的工作"
    text: "目标由引擎认领，而不是由通话会话认领。"
    maturity: durable-engine
  - name: "协议中的实时媒体"
    text: "通过实时传输层承载语音和视频的同一套消息。"
    maturity: realtime-media
architecture:
  text: "低延迟交互运行在语音网关和对话流中；已接受的工作运行在引擎中，并记入其操作账本（Ledger）。两者在对话处交汇，而不在音频管线之内。"
  links:
    - { label: "对话", url: "docs/concepts/conversations/" }
    - { label: "执行模型", url: "docs/concepts/execution-model/" }
next:
  label: "阅读对话模型"
  url: "docs/concepts/conversations/"
  text: "了解消息、进度和结果如何送达每一个客户端。"
related: [customer-service, persistent-assistants]
---
