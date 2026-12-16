---
title: "社内エンタープライズ向けエージェント基盤"
description: "チームは環境をまたいでエージェントをデプロイ・運用しながら、基盤の機能とガバナンスを共有します。"
weight: 5
type: solutions
params:
  tag: "エンタープライズのエージェント基盤"
  headline: "すべてのチームのための、一つのインフラ基盤。"
  mascot: "architect"
  card: "チームをまたいでエージェントを構築・提供・統制する共有インフラ。"
  illustration: "story-enterprise-platform"
  alt: "複数のチームが、一つのコントロールプレーンを通じて、異なる環境のフリートへエージェントを届ける様子"
problem:
  title: "どのチームも、自前のエージェント基盤を作っている"
  paragraphs:
    - "共有の土台がないと、各チームがそれぞれランタイムを選び、会話の保存方法を決め、デプロイスクリプトを書きます。セキュリティレビューは毎回ゼロから始まり、どのバージョンのどのエージェントがどこで動いているのか、誰にも言えません。"
    - "プラットフォームチームには、エージェントを記述し、環境間で昇格させ、実際に動いているものを把握する共通の方法が必要です。全チームを一つのクラスターに縛る必要はありません。"
scenario:
  title: "チームをまたいだ、ドラフトから本番まで"
  steps:
    - who: "プロダクトチーム"
      text: "エージェントをファイルに記述して Git で管理し、適用します。同じファイルを二度適用しても何も変わりません。"
    - who: "プラットフォームチーム"
      text: "不変のバージョンを公開し、dev にロールアウトして評価を記録し、カナリアで本番へ昇格します。"
    - who: "フリートエージェント"
      text: "各環境のフリートエージェントが目標状態を取得し、リリースのダイジェストを検証して、適用した内容を報告します。"
    - who: "セキュリティ"
      text: "アカウント単位のデータは行レベルセキュリティで強制され、すべての変更に実行者が記録されます。"
fit:
  yes:
    - "複数のチームがエージェントを提供しており、プラットフォームチームはどのバージョンがどこで動いているか把握する必要がある。"
    - "エージェントが複数のクラスター、リージョン、ファイアウォール内のサイトで動いている。"
    - "セキュリティ部門がアカウント単位のデータと、誰が何を変更したかの記録を求めている。"
  no:
    - "一つのチームが一か所で一つのエージェントを動かしている。単一のランタイムで足りるかもしれません。"
capabilities:
  - name: "宣言的なリソース"
    text: "Agent、AgentRelease、AgentRollout、Evaluation、Environment を robotelos apply で適用します。"
    maturity: declarative-resources
  - name: "フリートの調整"
    text: "フリートごとの目標状態、ダイジェストの検証、観測された状態。"
    maturity: fleet-sync
  - name: "テナント分離"
    text: "PostgreSQL の行レベルセキュリティでアカウントを分離します。"
    maturity: tenant-isolation
  - name: "可観測性"
    text: "実行、オペレーション、モデル呼び出しの OpenTelemetry スパンとメトリクス。"
    maturity: opentelemetry
  - name: "リリース済みバージョンの提供"
    text: "ゲートウェイとエンジンは、固定されたリリースに対して会話を受け付けます。"
    maturity: serve-releases
architecture:
  text: "コントロールプレーンは、定義と目標状態を専用のデータベースに保持します。各データプレーンは、会話と実行を別のデータベースに保持します。フリートエージェントは、プッシュされるのではなく自分でプルすることで、この二つをつなぎます。"
  links:
    - { label: "エージェントと環境", url: "docs/concepts/agents-and-environments/" }
    - { label: "フリート", url: "docs/concepts/fleets/" }
    - { label: "段階的にリリースする", url: "docs/operate/release-gradually/" }
next:
  label: "エージェントを提供する"
  url: "docs/operate/ship-an-agent/"
  text: "robotelos コマンドで、一つのエージェントをドラフトから本番まで進めます。"
related: [agentic-automation, customer-service]
---
