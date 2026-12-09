---
title: "ターミナルから会話する"
description: "ローカルスタックを起動し、各トランスポートでモックエージェントとターミナルから会話します。"
weight: 4
aliases:
  - /docs/examples/cli/
  - /docs/build/examples/cli/
---

コマンドはすべてリポジトリのルートから実行します。ツールは `go build` で一度ビルドするか、`go run` で直接実行します。

## ターミナルでサーバーと会話する

モックエージェント付きのローカルスタックを起動します。PostgreSQL のために Docker が必要です。

```bash
go run ./runtime/cmd/robotelos dev up
```

2 つ目のターミナルで、既定のトランスポートである SSE を使って会話を開きます(クライアントは `dev up` が保存したトークンを読み取ります)。

```bash
go run ./protocol/cmd/robotelos-chat -transport sse
```

メッセージを入力すると、モックエージェントが返信します。`run ` で始まるメッセージを入力すると、承認の流れを確認できます。

```text
run ls -la
```

エージェントはコマンドを「実行」する前に承認を求めます。承認への回答はクライアントから行います。やり方は次の例で示します。

他のトランスポートやトークンも試せます。

```bash
go run ./protocol/cmd/robotelos-chat -transport ws                      # WebSocket
go run ./protocol/cmd/robotelos-chat -transport grpc                    # gRPC
go run ./protocol/cmd/robotelos-chat -token demo-bob                    # the second demo principal
```

## 次のステップ

- PostgreSQL データベースをマイグレーションするには、[データベースマイグレーション](/docs/deploy/database-migrations/)を参照してください。
- Docker で完全なローカルインスタンスを動かすには(`robotelos dev doctor`、`up`、`status`、`down`)、[クイックスタート](/docs/getting-started/quickstart/)に従ってください。
- トークンや複数レプリカを使ってゲートウェイを自分で動かすには、[ゲートウェイを動かす](/docs/deploy/run-the-gateway/)を参照してください。
- すべてのコマンドとフラグは[コマンドラインリファレンス](/docs/reference/cli/)を参照してください。
