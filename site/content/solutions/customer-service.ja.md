---
title: "オムニチャネルのカスタマーサービス"
description: "お客様は、進行中のタスクを失わずに、チャット、音声、モバイルの間を移動できます。"
weight: 2
type: solutions
params:
  tag: "オムニチャネルのカスタマーサービス"
  headline: "一つのカスタマージャーニー。チャネルの寄せ集めではなく。"
  mascot: "headset"
  card: "文脈と未完了の作業が、チャネルをまたいでお客様についていく。"
  illustration: "story-customer-journey"
  alt: "一つのカスタマージャーニーが、チャットから音声、モバイルでの承認へと移っていく様子"
problem:
  title: "チャネルがそれぞれ別の記憶を持っている"
  paragraphs:
    - "お客様はチャットで二重請求を説明し、チャットが止まると電話をかけ、同じ説明をもう一度します。各チャネルが会話のコピーを別々に持っているため、電話に出たエージェントは、返金がすでに審査中であることを知りません。"
    - "より難しいのは、言葉の裏にある作業です。来月からの料金プラン変更の確定と、審査中の請求異議は、進む速度が違います。しかもプラン変更を承認できるのは、アカウント名義人だけです。"
scenario:
  title: "一つのサービスジャーニーの中の三つのリクエスト"
  steps:
    - who: "お客様(チャット)"
      text: "オプションがなぜ二重に請求されたのか、そして来月から安いプランに切り替えたいと尋ねる。"
    - who: "お客様(通話)"
      text: "音声で続ける。エージェントは、システム間で引き継がれた要約ではなく、同じ未完了のリクエストを読む。"
    - who: "お客様(モバイル)"
      text: "料金プランの提案をインタラクティブな画面で受け取り、承認する。承認はアカウント名義人からのものだけが受理される。"
    - who: "プラットフォーム"
      text: "請求異議は審査中のまま、料金プランの変更を来月 1 日付けで確定する。この二つは互いに依存しないため。"
fit:
  yes:
    - "お客様が一つの案件の中で、チャット、音声、モバイルを行き来する。"
    - "アカウント名義人の承認が必要なリクエストと、単独で進めるべきリクエストがある。"
    - "どのチャネルのエージェントも、要約ではなく同じ未完了の作業を見る必要がある。"
  no:
    - "記録システムとしてのチケット管理が必要。Robotelos は会話と作業を保持するもので、CRM の代わりにはなりません。"
capabilities:
  - name: "共有された会話の状態"
    text: "すべてのチャネルは、連続して再生できる履歴を持つ一つの会話のクライアントです。"
    maturity: conversation-protocol
  - name: "意思決定のための生成 UI"
    text: "承認は A2UI の画面として描画され、表示できないチャネルにはプレーンテキストのフォールバックがあります。"
    maturity: a2ui-surfaces
  - name: "権限を持つ応答者"
    text: "承認には、誰が答えられるかが指定されます。ほかの人からの回答や、遅れた回答は拒否されます。"
    maturity: approvals
  - name: "もう一つのクライアントとしての音声"
    text: "音声ゲートウェイは、別のボットを動かすのではなく、同じ会話に参加します。"
    maturity: voice
architecture:
  text: "チャネルは、SSE、WebSocket、gRPC 上の会話プロトコルで接続します。ゲートウェイは会話ごとに一つのフィードを PostgreSQL に保持し、各チャネルは自分のカーソルから購読します。"
  links:
    - { label: "会話", url: "docs/concepts/conversations/" }
    - { label: "承認", url: "docs/concepts/approvals/" }
    - { label: "トランスポート", url: "docs/specification/transports/" }
next:
  label: "最初のエージェントを作る"
  url: "docs/getting-started/create-your-first-agent/"
  text: "Web の Console で、robotelos コマンドで、または Claude に頼んで。"
related: [voice, persistent-assistants]
---
