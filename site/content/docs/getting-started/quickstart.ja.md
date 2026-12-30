---
title: "クイックスタート"
description: "robotelos コマンドラインツールで Robotelos を手元のマシンで動かし、エージェントと会話します。"
weight: 2
aliases:
  - /docs/get-started/quickstart/
---

このガイドでは、完全な Robotelos インスタンスを手元のマシンで動かし、それと会話する方法を説明します。必要なのは Docker です。ステップ 1 では、署名付きのプレリリースからプログラムをダウンロードするので、Go は要りません。自分でビルドしたい場合は、下の「ソースからビルドする」を参照してください。組み込みのエージェントと会話できたら、[自分のエージェントを作ります](/docs/getting-started/create-your-first-agent/)。コンソール、`robotelos apply -f`、または Claude への依頼で作れます。

## ステップ 1: ツールを入手する

> **プレリリース。** ツールは `snapshot` リリースのものです。`main` が変わるたびに作り直される開発ビルドで、サポート対象のバージョンではなく、本番向けでもありません。ファイルは予告なく置き換えられるので、以下のファイル名は例です。現在の名前は `checksums.txt` から読み取ってください。3 つのアーカイブの合計は約 150 MB です。

リリースは公開されているので、ログインは要りません。まず `checksums.txt` とその署名をダウンロードし、ほかのものを信用する前に `cosign` で署名を確認します。確認に失敗したら、そこで止め、ファイルを実行しないでください。

先にダウンロード用フォルダーを作ります。

```powershell
New-Item -ItemType Directory C:\robotelos\dl -Force | Out-Null
```

```bash
mkdir -p ~/robotelos/dl
```

`cosign` が必要です。[sigstore/cosign のリリース](https://github.com/sigstore/cosign/releases)にある単一のファイルです。お使いのシステム用のファイル(たとえば `cosign-windows-amd64.exe`)と、同じリリースの `cosign_checksums.txt` をダウンロードします。ファイルの SHA-256 を、そこにある該当行と比べてください。ファイルは、Windows では `C:\robotelos\dl` に `cosign-windows-amd64.exe` という名前で、Linux と macOS では `~/robotelos/dl` に `cosign` という名前で置きます(Linux と macOS では `chmod +x cosign` も実行します)。

**Windows(PowerShell)。** このブロックは、ダウンロード、確認、展開を行います。署名またはチェックサムが合わないとエラーで止まり、何も展開されません。コマンドは [Install from published artifacts](/docs/getting-started/install/)(英語)のもので、そこでは Windows PowerShell 5.1 で実行されています。確認に失敗したときにブロックを止めるための変更部分は、実行していません。

```powershell
& {
  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue'
  $dl = 'C:\robotelos\dl'
  $bin = 'C:\robotelos\bin'
  New-Item -ItemType Directory $dl, $bin, 'C:\robotelos\tuf' -Force | Out-Null
  Set-Location $dl
  $base = 'https://github.com/robotelos/robotelos/releases/download/snapshot'
  Invoke-WebRequest "$base/checksums.txt" -OutFile checksums.txt
  Invoke-WebRequest "$base/checksums.txt.sigstore.json" -OutFile checksums.txt.sigstore.json

  # 1. The signature comes first. Only the snapshot workflow on main is accepted.
  $env:TUF_ROOT = 'C:\robotelos\tuf'
  .\cosign-windows-amd64.exe verify-blob checksums.txt `
    --bundle checksums.txt.sigstore.json `
    --certificate-identity 'https://github.com/robotelos/robotelos/.github/workflows/snapshot.yml@refs/heads/main' `
    --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'
  if ($LASTEXITCODE -ne 0) { throw 'The signature check failed. Stop here.' }

  # 2. Read the archive names from the signed file, and download them.
  $names = @(Get-Content checksums.txt | ForEach-Object { ($_ -split '\s+')[1] } |
    Where-Object { $_ -match '^(robotelos|robotelos-server|robotelos-tools)_.*_windows_amd64\.zip$' })
  if ($names.Count -ne 3) { throw "Expected 3 archives in checksums.txt, found $($names.Count)." }
  foreach ($n in $names) { Invoke-WebRequest "$base/$([uri]::EscapeDataString($n))" -OutFile $n }

  # 3. Compare each archive with its line in checksums.txt.
  foreach ($n in $names) {
    $want = ((Get-Content checksums.txt | Where-Object { $_ -match [regex]::Escape($n) + '$' }) -split '\s+')[0]
    $got = (Get-FileHash $n -Algorithm SHA256).Hash.ToLower()
    if ($got -ne $want) { throw "Checksum mismatch for $n. Stop here." }
  }

  # 4. Unpack all three into one folder.
  foreach ($n in $names) { Expand-Archive $n -DestinationPath $bin -Force }
  & "$bin\robotelos.exe" version
  Set-Location $bin
}
```

バージョン行にはスナップショットの名前が出ます。たとえば `robotelos 0.0.0-dev.504+e955622` です。ファイル名は `robotelos.exe` と `robotelos-chat.exe` で、`.\robotelos.exe` のように実行します。以下のコマンドはすべて `C:\robotelos\bin` で実行してください。このブロックを実行した後は、そのフォルダーにいます。新しい PowerShell ウィンドウでは、先に `Set-Location C:\robotelos\bin` で移動します。

**Linux と macOS。** これらのコマンドはテストしていません。`os` には `linux` か `darwin`、`arch` には `amd64` か `arm64` を設定します。ブロックは、あれば `sha256sum` を使い、macOS では `shasum -a 256` を使います。

```bash
bash <<'EOF'
  set -eu
  os=linux      # linux or darwin
  arch=amd64    # amd64 or arm64
  base=https://github.com/robotelos/robotelos/releases/download/snapshot
  mkdir -p "$HOME/robotelos/dl" "$HOME/robotelos/bin"
  cd "$HOME/robotelos/dl"
  curl -fsSL -o checksums.txt "$base/checksums.txt"
  curl -fsSL -o checksums.txt.sigstore.json "$base/checksums.txt.sigstore.json"

  # 1. The signature comes first. Only the snapshot workflow on main is accepted.
  ./cosign verify-blob checksums.txt \
    --bundle checksums.txt.sigstore.json \
    --certificate-identity 'https://github.com/robotelos/robotelos/.github/workflows/snapshot.yml@refs/heads/main' \
    --certificate-oidc-issuer 'https://token.actions.githubusercontent.com'

  # 2. Read the archive names from the signed file, and download them.
  names=$(awk -v s="_${os}_${arch}.tar.gz" \
    '$2 ~ /^(robotelos|robotelos-server|robotelos-tools)_/ && substr($2, length($2) - length(s) + 1) == s { print $2 }' checksums.txt)
  [ "$(printf '%s\n' "$names" | wc -l)" -eq 3 ] || { echo "Expected 3 archives in checksums.txt." >&2; exit 1; }
  for n in $names; do
    curl -fsSL -o "$n" "$base/$(printf '%s' "$n" | sed 's/+/%2B/g')"
  done

  # 3. Compare each archive with its line in checksums.txt.
  if command -v sha256sum >/dev/null 2>&1; then sum='sha256sum'; else sum='shasum -a 256'; fi
  for n in $names; do
    want=$(awk -v n="$n" '$2 == n { print $1 }' checksums.txt)
    got=$($sum "$n" | awk '{ print $1 }')
    [ "$got" = "$want" ] || { echo "Checksum mismatch for $n. Stop here." >&2; exit 1; }
  done

  # 4. Unpack all three into one folder.
  for n in $names; do tar -xzf "$n" -C "$HOME/robotelos/bin"; done
  "$HOME/robotelos/bin/robotelos" version
EOF
```

このブロックは専用の `bash` で動くため、お使いのシェルのディレクトリは変わりません。展開したフォルダーに自分で移動し、以下のコマンドはすべてそこから `./robotelos` と `./robotelos-chat` として実行してください。

```bash
cd ~/robotelos/bin
```

3 つのアーカイブを 1 つのフォルダーに入れるのは意図的です。`dev up` はサーバー側のプログラムを `robotelos` の隣で探し、バージョンが違うプログラムは受け付けません。

**実行したこと。** これらのダウンロードを使い、Windows で、インストールのページはダウンロード、署名とチェックサムの確認、自分で用意した 2 つの PostgreSQL コンテナーを使う `dev up`、サインイン、組み込みエージェントとのチャット、`dev down` を実行しました。ステップ 3 の標準の `dev up`(専用のコンテナーを起動します)、ステップ 4 のチャット、`run ls -la` の承認は、ダウンロードしたファイルでは実行していません。チャットのプロンプトに 1 行入力することは、テストしていません。Linux と macOS もテストしていません。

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

`dev up` が触るのは、自分で作った Docker のコンテナーとボリュームだけです。使う名前のコンテナーやボリュームがほかのものだった場合は、その名前を示し、何も変更しません。以前のバージョンの `dev up` で作った自分の PostgreSQL データ用ボリュームなら、`./robotelos dev up --adopt-database` で一度だけ引き継ぎます。引き継ぐのはデータ用データベースだけです。以前のバージョンのコントロールプレーン用データベースはすでに記録されていて、通常は何も要りません。記録されていないコントロールプレーン用ボリュームは拒否され、メッセージにその名前が出ます。その場合は、名前を空けるか、`--control-database-url-file` でコントロールプレーンに別の PostgreSQL を与えてください。拒否を避けるためにボリュームを削除しないでください。中のデータをすべて失ってよい場合を除きます。`docker volume rm` は完全に削除します。

このコマンドは `dev` という名前の接続も保存し、現在の接続にします。2 つ目のターミナルを開き、同じフォルダーにもう一度移動します(`cd ~/robotelos/bin`、Windows では `Set-Location C:\robotelos\bin`)。新しいターミナルはフォルダーを引き継ぎません。そこで接続を確認します。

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

`--volumes` を付けると、データも削除します。削除されるのは、`dev up` が作ったボリュームだけです。引き継いだボリュームは残り、`dev down` はそれを削除する `docker volume rm` コマンドを表示します。

## ソースからビルドする

コードを変更したいとき、またはダウンロードのないシステムで動かすときは、プログラムを自分でビルドします。Go 1.27(`go.mod` で固定されているバージョン)が必要です。5 つすべてを同じコミットからビルドしてください。`dev up` は、バージョンが違うプログラムを受け付けません。

```bash
git clone https://github.com/robotelos/robotelos.git
cd robotelos
go build -o bin/ ./cmd/robotelos ./cmd/robotelos-chat ./cmd/robotelos-migrate ./cmd/robotelos-data-plane ./cmd/robotelos-control-plane
```

プログラムは `bin/` に並んで置かれます。このガイドのコマンドは、そのフォルダーで実行してください。Windows では、ファイル名は `.exe` で終わります。

## 次のステップ

{{< gopher pose="celebrate" >}}

- コンソール、コマンドライン、または Claude で[最初のエージェントを作る](/docs/getting-started/create-your-first-agent/)。
- [エージェントを出荷する](/docs/operate/ship-an-agent/)で本番に出す。
- すべてのコマンドは[コマンドラインツールのリファレンス](/docs/reference/cli/)で確認する。
- うまくいかないときは[トラブルシューティング](/docs/troubleshooting/common-problems/)を参照する。
