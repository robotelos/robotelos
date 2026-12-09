<!--
SPDX-FileCopyrightText: 2026 Robotelos contributors
SPDX-License-Identifier: Apache-2.0
-->
# Translating the Robotelos site

English is the source. German (`de`), Simplified Chinese (`zh`) and Japanese (`ja`) are translations.

## Where the text lives

| What | English source | Translation |
| --- | --- | --- |
| Page copy | `data/<name>.yaml` | `data/<lang>/<name>.yaml` (a full copy with translated values; a missing file falls back to English) |
| Short interface strings | `i18n/en.yaml` | `i18n/<lang>.yaml` (same keys) |
| Pages | `content/**/name.md` | `content/**/name.<lang>.md` next to the English file |
| Menus | `hugo.yaml` (`menu.main`, `menu.resources`) | `config/_default/menus.<lang>.yaml` (same entries and URLs, translated `name` and `pre`) |

A page that has no translation is not generated in that language, and links to it go to the English page. The docs and the blog are English only.

## What to translate and what not

- Translate display text: titles, headings, lead paragraphs, button and link labels, captions, alt texts, aria labels, list items, descriptions.
- Do not change keys, ids, anchors, URLs and site paths, enum-like values (`state`, `tone`, `level`, `role`, `focal`, icon and image names), placeholders such as `{n}`, `{link}`, `{verb}`, `{url}`, HTML tags and entities, code, commands, file names, CSS class names.
- Keep the structure of every file identical to the English file, so that a later English change shows up as a clear difference.
- Product and protocol names stay in English: Robotelos, Console, CLI, SDK, MCP, RoboCoP, Gateway, A2A, AG-UI, A2UI, PostgreSQL, Kubernetes, OpenTelemetry, GitHub, Apache-2.0, UNKNOWN, and the names of the three layers (Goal Manager, Task Planner, Behavior Tree). A short gloss in the target language on first use is fine.
- Keep length close to the English text; the layouts are tight. Do not add or drop sentences.
- Numbers, dates and times: use the local format (for example `19:00`, "7 pm" becomes "19 Uhr" in German, "19時" in Japanese, "晚上7点" in Chinese). The dinner story stays the same story.
- Tone: clear and plain, like the English. German: formal "Sie" is not needed, address the reader directly and neutrally ("Sie" is acceptable; be consistent). Chinese: Simplified, mainland usage, no spaces between Chinese and Latin characters is acceptable but keep a space around inline code. Japanese: です/ます, no overly formal keigo.

## Glossary

| English | de | zh (简体) | ja |
| --- | --- | --- | --- |
| goal | Ziel | 目标 | ゴール |
| task | Aufgabe | 任务 | タスク |
| agent | Agent | 智能体 | エージェント |
| durable execution | dauerhafte Ausführung | 持久执行 | 永続的な実行 |
| orchestration | Orchestrierung | 编排 | オーケストレーション |
| approval | Freigabe | 审批 | 承認 |
| control plane | Control Plane | 控制平面 | コントロールプレーン |
| fleet | Fleet | Fleet(运行时集群) on first use, then Fleet | フリート |
| ledger | Ledger | 账本(Ledger) on first use, then 账本 | 台帳(Ledger) on first use, then 台帳 |
| fencing | Fencing | 隔离令牌(fencing) | フェンシング |
| conversation | Unterhaltung | 对话 | 会話 |
| client | Client | 客户端 | クライアント |
| gateway | Gateway | 网关 | ゲートウェイ |
| effect | Effekt | 副作用(effect) | エフェクト(外部への作用) |
| outcome | Ergebnis | 结果 | 成果 |
| settled (goal state) | abgeschlossen | 已完成确认 | 確定 |
| self-hosted | selbst gehostet | 自托管 | セルフホスト |
| enterprise | Enterprise | 企业版 / 企业 | エンタープライズ |
| open source | Open Source | 开源 | オープンソース |
| pre-release | Vorabversion | 预发布 | プレリリース |
| maturity: available / experimental / planned | verfügbar / experimentell / geplant | 可用 / 实验性 / 计划中 | 利用可能 / 実験的 / 計画中 |

Keep one term for one concept within a language. When unsure, keep the English term.
