---
title: "全渠道客户服务"
description: "客户在聊天、语音和移动端之间切换，正在处理的任务不会丢失。"
weight: 2
type: solutions
params:
  tag: "全渠道客户服务"
  headline: "一段客户旅程，而不是一堆渠道。"
  mascot: "headset"
  card: "上下文和未完成的工作，跟随客户跨越各个渠道。"
  illustration: "story-customer-journey"
  alt: "一段客户旅程，从聊天转到语音，再到移动端的审批"
problem:
  title: "每个渠道都有自己的记忆"
  paragraphs:
    - "客户在聊天中说明被重复扣款，聊天卡住后打来电话，又得重新说一遍。每个渠道都保存着一份各自的对话副本，所以电话那头的智能体并不知道退款已经在审核中。"
    - "更难的是文字背后的工作。已确认下月生效的套餐变更，和仍在审核中的争议扣款，进展速度各不相同，而且只有账户持有人才能批准套餐变更。"
scenario:
  title: "一次服务旅程中的三个请求"
  steps:
    - who: "客户，在聊天中"
      text: "询问为什么附加服务被扣了两次费，并要求从下个月起改用更便宜的套餐。"
    - who: "客户，在通话中"
      text: "转到语音继续。智能体读取的是同样的未完成请求，而不是系统之间传递的摘要。"
    - who: "客户，在移动端"
      text: "以交互界面的形式收到套餐方案并批准。该批准只接受来自账户持有人的操作。"
    - who: "平台"
      text: "确认套餐变更于下月 1 日生效，同时争议扣款继续审核，因为这两件事互不依赖。"
fit:
  yes:
    - "客户在同一个案例中会在聊天、语音和移动端之间切换。"
    - "有些请求需要账户持有人批准，另一些则必须独立推进。"
    - "任何渠道上的智能体都必须看到同样的未完成工作，而不是一份摘要。"
  no:
    - "你需要一个工单系统作为权威记录。Robotelos 保存对话和工作，并不取代你的 CRM。"
capabilities:
  - name: "共享的对话状态"
    text: "每个渠道都是同一个对话的客户端，拥有连续且可重放的历史。"
    maturity: conversation-protocol
  - name: "用于决策的生成式 UI"
    text: "审批以 A2UI 界面呈现，对无法显示它的渠道提供纯文本回退。"
    maturity: a2ui-surfaces
  - name: "有授权的应答者"
    text: "审批会指明谁可以回答；其他人的回答或迟到的回答都会被拒绝。"
    maturity: approvals
  - name: "语音只是另一种客户端"
    text: "语音网关加入同一个对话，而不是运行一个独立的机器人。"
    maturity: voice
architecture:
  text: "各渠道通过 SSE、WebSocket 或 gRPC 上的对话协议接入。网关在 PostgreSQL 中为每个对话保存一条事件流；每个渠道从自己的游标开始订阅。"
  links:
    - { label: "对话", url: "docs/concepts/conversations/" }
    - { label: "审批", url: "docs/concepts/approvals/" }
    - { label: "传输层", url: "docs/specification/transports/" }
next:
  label: "创建你的第一个智能体"
  url: "docs/getting-started/create-your-first-agent/"
  text: "可以在 Web Console 中、用 robotelos 命令，或者直接请 Claude 来完成。"
related: [voice, persistent-assistants]
---
