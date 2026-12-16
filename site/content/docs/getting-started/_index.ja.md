---
title: "はじめに"
description: "初めての方のためのガイド付きの道筋です。Robotelos を理解し、robotelos コマンドラインツールで動かし、何かを作り、モデルを学びます。"
weight: 2
aliases:
  - /docs/get-started/
no_list: true
---

Robotelos は初めてですか。次の 4 つのステップに沿って進めてください。各ステップは数分で終わり、前のステップの上に積み上がります。

## 1. Robotelos が何かを理解する

まず [Robotelos とは](/docs/overview/what-is-robotelos/)で概要をつかみ、次に [なぜ Robotelos か](/docs/overview/why-robotelos/)で解決する課題を読みます。お使いのマシンに必要なものは[要件とサポート](/docs/getting-started/requirements/)で確認してください。

## 2. `robotelos` ツールで動かす

[クイックスタート](/docs/getting-started/quickstart/)では、コマンドラインツールの使い方を順に説明します。マシンを確認し、1 つのコマンドで完全なローカルインスタンスを起動し、2 つ目のターミナルからエージェントと会話します。Docker があれば約 5 分です。

最もよく使うコマンドは次のとおりです。

```bash
./robotelos dev doctor        # check your machine
./robotelos dev up            # start a local instance
./robotelos-chat              # chat with it
./robotelos dev down          # stop the database when you are done
```

すべてのコマンドは[コマンドラインツールのリファレンス](/docs/reference/cli/)で説明しています。

## 3. 自分のエージェントを作る

[最初のエージェントを作る](/docs/getting-started/create-your-first-agent/)では、3 つの方法を紹介します。Web コンソール、`robotelos apply -f` を使ったコマンドライン、そして Robotelos MCP サーバー経由で Claude に頼む方法です。エージェントを作るためにプログラムを書く必要はありません。作ったら、[本番に出荷します](/docs/operate/ship-an-agent/)。

## 4. モデルを学ぶ

[コンセプト](/docs/concepts/)を、並んでいる順に読んでください。最初は[アーキテクチャ](/docs/concepts/architecture/)、次に[会話](/docs/concepts/conversations/)です。正確な規則が必要になったら[仕様](/docs/specification/)を参照します。インスタンスを他の人と共有する前に、[本番運用のメモ](/docs/getting-started/production-notes/)を確認してください。
