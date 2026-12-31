---
title: "クイックスタート"
description: "公開済みの Robotelos をインストールし、ローカルでデモエージェントとチャットします。"
weight: 2
aliases:
  - /docs/get-started/quickstart/
---

Docker を起動しておいてください。デモチャットはアカウントや API キーなしで使えます。

## 1. インストールする

Linux と macOS では、配布ファイルの署名を検証するために [Cosign](https://docs.sigstore.dev/cosign/system_config/installation/) が必要です。インストーラーが CLI、ローカルサーバー、チャットツールをまとめてインストールします。

```bash
curl -fsSLo install-robotelos.sh https://raw.githubusercontent.com/robotelos/robotelos/main/scripts/install.sh &&
sh install-robotelos.sh --snapshot
```

必要に応じてインストール先を `PATH` に追加します。Windows では[公開バイナリの手順](/docs/getting-started/install/#part-a-run-the-binaries-on-windows)（英語）に従い、`.exe` ファイルを実行してください。

## 2. ローカル環境を起動する

```bash
robotelos dev up
```

初回起動には数分かかることがあります。`Try it:` が表示されたら、ターミナルを開いたままにします。デモエージェント、チャットサーバー、ローカルデータベースのほか、サインインと管理 API も起動します。ターミナルにアドレスとサインイン手順が表示されます。

## 3. デモエージェントと話す

別のターミナルを開き、チャットを起動します。

```bash
robotelos-chat
```

`Hello` と入力して Enter を押すと、`You said: Hello` と返ってきます。

## 4. 終了する

両方のターミナルで Ctrl+C を押し、次のコマンドを実行します。サービスが停止し、データは次回の起動まで残ります。

```bash
robotelos dev down
```

## 次のステップ

- [最初のエージェントを作る](/docs/getting-started/create-your-first-agent/)
- [コンソールツアーを開く](/tour/#tour-console)
