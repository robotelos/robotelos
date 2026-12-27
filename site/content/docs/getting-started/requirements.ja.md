---
title: "要件とサポート"
description: "Robotelos を動かすのに必要なものと、どのプラットフォームで何がテスト済みかを説明します。"
weight: 1
---

[クイックスタート](/docs/getting-started/quickstart/)の前に、このページを確認してください。Robotelos の使い方ごとに必要なものを挙げ、プロジェクトがテストしているものとしていないものをありのままに示します。

## 必要なもの

| やりたいこと | 必要なもの |
|---|---|
| `robotelos dev` でローカルインスタンスを動かす | 起動中の Docker エンジン。ソースからビルドする場合は Go 1.27 も必要です。`robotelos dev doctor` がマシンを確認します。公開済みのバイナリを使うには [Install from published artifacts](/docs/getting-started/install/)(英語)を参照してください |
| ソースからビルドする | `go.mod` で固定された Go ツールチェーン(現在は `go1.27.5`)。Go 1.21 以降では、`GOTOOLCHAIN` が既定値のままなら固定されたツールチェーンが自動でダウンロードされます |
| ゲートウェイを自分で動かす | PostgreSQL、2 つのデータベースロール(アプリケーションロールとワーカーロール)、トークンファイル。[ゲートウェイを動かす](/docs/deploy/run-the-gateway/)を参照してください |
| Kubernetes にインストールする | ガイド付きの 2 クラスタートライアルには Docker、`kind`、`kubectl`、`helm`。自分の環境へのインストールには Kubernetes クラスター、OIDC プロバイダー、PostgreSQL。[フリート](/docs/concepts/fleets/)を参照してください |
| コンソールやドキュメントを開発する | Node.js、およびこのサイト用の Hugo と Dart Sass。[コントリビュート](/docs/project/contributing/)を参照してください |

## ポート

ローカルインスタンスとゲートウェイは、既定で次のポートを使います。

| ポート | 用途 |
|---|---|
| `8787` | HTTP: Server-Sent Events、WebSocket、`/healthz`、`/readyz` |
| `8788` | gRPC(無効にするには `ROBOTELOS_GATEWAY_GRPC_ADDR=off` を設定します) |

## テスト済みの範囲

| 領域 | テスト環境 | 備考 |
|---|---|---|
| ビルド、ユニットテスト、統合テスト | CI 上の Linux(Ubuntu)、Go 1.27.5 | CI マトリクスにある唯一の OS です |
| macOS と Windows | メンテナーが使用。CI の対象外 | クイックスタートに Windows 用のコマンドを載せています。ここでの失敗はバグとして報告してください |
| PostgreSQL | 統合テストでは 17.6、`robotelos dev` のコンテナでは 16 | ゲートウェイは行レベルセキュリティを必要とし、起動時に確認します |
| Kubernetes | インストールテストと障害テストでは `kind` クラスター | Kubernetes のバージョンごとのサポート表はまだありません |
| Agent Substrate ホスティング | 実クラスターでは未検証 | 実験的なものとして扱ってください |

お使いのプラットフォームがこの表にない場合、動く可能性はありますが、誰も確認していません。

## 次のステップ

- [クイックスタート](/docs/getting-started/quickstart/)
- インスタンスを他の人に公開する前に[本番運用のメモ](/docs/getting-started/production-notes/)
- `robotelos dev doctor` が問題を報告したら[トラブルシューティング](/docs/troubleshooting/common-problems/)
