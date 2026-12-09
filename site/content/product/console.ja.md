---
title: "Console"
description: "アカウント、エージェント、カタログ、設定を扱うブラウザーのワークスペース。サインインは OIDC プロバイダー経由です。"
weight: 10
tag: "セルフホスト"
headline: "自分で管理するインフラ上でワークスペースを運用"
mascot: "console"
cta:
  - label: "クイックスタート"
    url: "/docs/getting-started/quickstart/"
    primary: true
  - label: "アーキテクチャ"
    url: "/docs/concepts/architecture/"
---

Console は、コントロールプレーンの運用者向け画面です。アカウント、メンバー、エージェントのカタログ、リリース、個人プロフィールの操作を扱います。CLI や MCP サーバーと同じ API を使い、別個の管理用 API はありません。

## こんなときに

- エージェントとロールアウトの日常的な管理をブラウザーで行う。
- チームが自社の IdP に対する OIDC サインインを必要としている。
- Control API によるスクリプト操作と同じことをしたい。

## 動かす場所

自分のノート PC やクラスター上で、運用しているゲートウェイに接続して動かします。現時点のオープンソースの構成では、ホスト型 Console の提供は必須ではありません。

## 次に読む

- [クイックスタート](/docs/getting-started/quickstart/): ゲートウェイと Console をローカルで動かします。
- [権限](/docs/reference/permissions/): アカウントのロールと、それぞれにできること。
