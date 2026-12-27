---
title: "クイックスタート"
description: "robotelos コマンドラインツールで Robotelos を手元のマシンで動かし、約 5 分でエージェントと会話します。"
weight: 2
aliases:
  - /docs/get-started/quickstart/
---

このガイドでは、完全な Robotelos インスタンスを手元のマシンで動かし、それと会話する方法を説明します。必要なのは Docker と、ソースからビルドする場合の Go 1.27 です。ビルドしない方法は [Install from published artifacts](/docs/getting-started/install/)(英語)を参照してください。組み込みのエージェントと会話できたら、[自分のエージェントを作ります](/docs/getting-started/create-your-first-agent/)。コンソール、`robotelos apply -f`、または Claude への依頼で作れます。

## ステップ 1: ツールを入手する

リポジトリをクローンし、2 つのコマンドラインプログラムをビルドします。

```bash
git clone https://github.com/robotelos/robotelos.git robotelos
cd robotelos
go build -o robotelos ./cmd/robotelos
go build -o robotelos-chat ./cmd/robotelos-chat
```

Windows では、ファイル名は `robotelos.exe` と `robotelos-chat.exe` になり、`.\robotelos.exe` のように実行します。

## ステップ 2: マシンを確認する

```bash
./robotelos dev doctor
```

このコマンドは、Docker、設定フォルダー、Robotelos が使うポートを確認し、問題をすべてまとめて表示します。失敗した項目があれば直して、もう一度実行してください。

## ステップ 3: インスタンスを起動する

```bash
./robotelos dev up
```

Docker で PostgreSQL データベースを起動し、データベースのセットアップを適用し、組み込みのモックエージェント付きでゲートウェイを起動します。サインインも起動します。専用のデータベースを持つコントロールプレーンと、ユーザー `dev` が 1 人いる Keycloak コンテナーです。パスワードは `~/.robotelos/dev/credentials/dev-user-password` にあります。コマンドはこのパスと CLI からサインインするコマンドを表示し、パスワードは表示しません。`dev` ユーザーはプラットフォームを管理します。Keycloak は起動のたびに作り直されるので、再起動後はもう一度サインインしてください。チャットだけをしたい場合は `--no-control-plane` を付けてください。このターミナルは開いたままにしてください。ゲートウェイは次のアドレスで待ち受けます。

- `127.0.0.1:8787`: HTTP と WebSocket
- `127.0.0.1:8788`: gRPC

このコマンドは `dev` という名前の接続も保存し、現在の接続にします。2 つ目のターミナルで確認します。

```bash
./robotelos context list
```

`*` が付いた行が現在のインスタンスです。

## ステップ 4: エージェントと会話する

2 つ目のターミナルで、`dev up` が保存した開発用トークンを使って接続します。

```bash
./robotelos-chat --transport sse --url http://127.0.0.1:8787
```

クライアントはこのトークンを `~/.robotelos/dev/token` から自動で読み取ります。別のトークンを使うには、先に設定します: `export ROBOTELOS_TOKEN=...`(PowerShell: `$env:ROBOTELOS_TOKEN = '...'`)。

メッセージを入力すると、モックエージェントが答えます。次に、こう入力してください。

```text
run ls -la
```

エージェントは、コマンドを実行する前にあなたの承認を求めます。

## ステップ 5: 停止して片付ける

最初のターミナルで Ctrl-C を押すと、ゲートウェイとコントロールプレーンが止まります。PostgreSQL コンテナーと Keycloak コンテナーは動いたままで、データベースのデータも残るので、次の `dev up` は素早く終わります。これらのコンテナーを削除するには、次を実行します。

```bash
./robotelos dev down
```

`--volumes` を付けると、データも削除します。

## 次のステップ

{{< gopher pose="celebrate" >}}

- コンソール、コマンドライン、または Claude で[最初のエージェントを作る](/docs/getting-started/create-your-first-agent/)。
- [エージェントを出荷する](/docs/operate/ship-an-agent/)で本番に出す。
- すべてのコマンドは[コマンドラインツールのリファレンス](/docs/reference/cli/)で確認する。
- うまくいかないときは[トラブルシューティング](/docs/troubleshooting/common-problems/)を参照する。
