---
title: "企业内部智能体平台"
description: "各团队在不同环境中部署和运维智能体，同时共享平台能力与治理。"
weight: 5
type: solutions
params:
  tag: "企业智能体平台"
  headline: "为每个团队提供统一的基础设施底座。"
  mascot: "architect"
  card: "共享的基础设施，用于跨团队构建、发布和治理智能体。"
  illustration: "story-enterprise-platform"
  alt: "多个团队通过同一个控制平面，将智能体发布到不同环境的 Fleet"
problem:
  title: "每个团队都在自建智能体技术栈"
  paragraphs:
    - "没有共享的基础，每个团队都会选择自己的运行时、自己的对话存储方式和自己的部署脚本。安全评审每次都要从头开始，也没有人能说清哪个版本的哪个智能体运行在哪里。"
    - "平台团队需要一种统一的方式来描述智能体、在环境之间晋升它们，并看清实际运行的内容，而不必强迫所有团队使用同一个集群。"
scenario:
  title: "跨团队，从草稿到生产"
  steps:
    - who: "产品团队"
      text: "在文件中描述智能体，保存在 Git 中并应用。同一个文件应用两次不会产生任何变化。"
    - who: "平台团队"
      text: "发布不可变的版本，先推到开发环境，记录一次评估，然后通过金丝雀发布晋升到生产环境。"
    - who: "Fleet Agent"
      text: "每个环境的 Fleet Agent 拉取期望状态，校验发布摘要，并上报已应用的内容。"
    - who: "安全团队"
      text: "账户范围内的数据由行级安全强制隔离，每一次变更都记录着是谁做出的。"
fit:
  yes:
    - "多个团队发布智能体，平台团队必须知道哪个版本运行在哪里。"
    - "智能体运行在多个集群、区域或防火墙后的站点中。"
    - "安全团队要求账户范围内的数据隔离，并留存谁改了什么的记录。"
  no:
    - "只有一个团队在一个地方运行一个智能体。单个运行时可能就足够了。"
capabilities:
  - name: "声明式资源"
    text: "使用 robotelos apply 应用 Agent、AgentRelease、AgentRollout、Evaluation 和 Environment。"
    maturity: declarative-resources
  - name: "Fleet 调谐"
    text: "按 Fleet 管理期望状态，校验摘要，并上报观测到的状态。"
    maturity: fleet-sync
  - name: "租户隔离"
    text: "账户在 PostgreSQL 中通过行级安全相互隔离。"
    maturity: tenant-isolation
  - name: "可观测性"
    text: "为运行、操作和模型调用提供 OpenTelemetry 跟踪和指标。"
    maturity: opentelemetry
  - name: "提供已发布版本的服务"
    text: "网关和引擎只接纳指向固定发布版本的对话。"
    maturity: serve-releases
architecture:
  text: "控制平面在自己的数据库中保存定义和期望状态。每个数据平面则在另一个数据库中保存对话和执行记录。Fleet Agent 通过主动拉取把两者连接起来，而不是被推送。"
  links:
    - { label: "智能体与环境", url: "docs/concepts/agents-and-environments/" }
    - { label: "Fleet", url: "docs/concepts/fleets/" }
    - { label: "渐进式发布", url: "docs/operate/release-gradually/" }
next:
  label: "发布一个智能体"
  url: "docs/operate/ship-an-agent/"
  text: "使用 robotelos 命令，把一个智能体从草稿带到生产环境。"
related: [agentic-automation, customer-service]
---
