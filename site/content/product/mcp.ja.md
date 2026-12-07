---
title: "MCP"
description: "IDE やツールのホストが、お客様のゲートウェイに対してアカウント単位の MCP ツールを呼び出します。"
weight: 30
tag: "IDE"
headline: "エディターの中でも同じテナンシーのルール"
mascot: "tools"
cta:
  - label: "Claude を接続"
    url: "/docs/getting-started/create-your-first-agent/#way-3-ask-claude"
    primary: true
---

MCP は、エディターやエージェントのホストを、Console や CLI と同じ認可の境界のまま Robotelos に接続します。すべてのツール呼び出しはサインイン中のアカウントに限定され、それはデータベースが強制します。

## こんなときに

- 開発者が Cursor、VS Code、独自の MCP ホストからカタログや管理の操作を実行する。
- 社内のプラットフォームツールを MCP に標準化する。

## 次に読む

- [最初のエージェントを作る](/docs/getting-started/create-your-first-agent/#way-3-ask-claude): Claude を接続し、必要なエージェントを説明します。
- [コントロールプレーン API](/docs/reference/control-plane-api/): 多くのツールの背後にある REST API。
