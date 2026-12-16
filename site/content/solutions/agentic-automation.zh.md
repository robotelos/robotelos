---
title: "长时间运行的智能体自动化"
description: "涉及工具、外部服务、审批、故障与恢复的多步骤工作。"
weight: 4
type: solutions
params:
  tag: "智能体自动化"
  headline: "经得起中断的复杂工作。"
  mascot: "gears"
  card: "包含审批、故障与恢复的多步骤工作。"
  illustration: "story-agentic-automation"
  alt: "涉及工具、审批以及故障后恢复的多步骤智能体工作"
problem:
  title: "重试造成的伤害可能比失败更大"
  paragraphs:
    - "自动化会调用智能体并不拥有的服务。当回复迟迟未到时，这个操作可能已经发生，也可能没有。盲目重试可能订下两张桌子，或重复付款；而直接放弃，则可能留下一个无人知晓的预订。"
    - "模型可以提出步骤，却无法凭空补上缺失的事实。它的计划和断言在影响现实世界之前，需要先经过代码的检查。"
scenario:
  title: "更换预订，同时避免重复预订"
  steps:
    - who: "请求"
      text: "在意大利餐厅的订位请求仍未得到答复时，把晚餐从意大利菜改成德国菜。"
    - who: "规划器"
      text: "模型提出一份计划。代码对照实际说过的内容，校验其结构、日期和取值，并将其编译。"
    - who: "Behavior Tree"
      text: "先执行对原请求的查询，并在旧预订可能仍然有效时，阻止新的预订。"
    - who: "审批"
      text: "取消费用需要你的同意。计划在等待期间不会占用任何 worker。"
    - who: "恢复"
      text: "某个 worker 重启。接替它的 worker 根据记录重建状态，并沿用相同的操作键继续执行。"
fit:
  yes:
    - "步骤会调用可能不响应的服务，盲目重试可能导致重复预订或重复付款。"
    - "某些操作需要先由人来决定才能执行。"
    - "事后你必须能说明发生了什么、哪些结果未知以及原因。"
  no:
    - "工作只是一次无害的调用，可以放心地再运行一次。"
capabilities:
  - name: "由代码检查的提案"
    text: "模型提案受模式约束，经过校验并编译成带摘要的计划；修复次数有上限。"
    maturity: goal-orchestration
  - name: "先记录，后派发"
    text: "每次外部调用在发出之前，都会以稳定的键记录下来；丢失的回复会变成 UNKNOWN。"
    maturity: durable-engine
  - name: "等待也是工作"
    text: "审批和输入是带有过期时间的已记录等待，因此重启不会丢失它们。"
    maturity: approvals
  - name: "作为受管资源的工具"
    text: "能力和 MCP 工具像智能体一样声明、版本化并逐步发布。"
    maturity: capability-resources
architecture:
  text: "引擎通过 fence epoch 和租约认领一次运行，仅在底层状态未发生变化时才提交每个决策，并通过提供方的查询接口解决结果不确定的情况。"
  links:
    - { label: "执行模型", url: "docs/concepts/execution-model/" }
    - { label: "命令与回执", url: "docs/concepts/commands-and-receipts/" }
    - { label: "目标与规划", url: "docs/concepts/goals-and-planning/" }
next:
  label: "阅读执行模型"
  url: "docs/concepts/execution-model/"
  text: "了解操作、隔离令牌和未知结果如何运作，以及哪些是不做保证的。"
related: [persistent-assistants, agent-platforms]
---
