---
title: "最初のエージェントを作る"
description: "Web コンソール、robotelos コマンドライン、または Robotelos MCP サーバー経由で Claude に普通の言葉で頼む方法で、エージェントを作ります。"
weight: 3
aliases:
  - /docs/build/
  - /docs/build/write-an-agent/
  - /docs/build/go-client/
  - /docs/build/examples/
  - /docs/build/examples/client-sdk/
  - /docs/build/examples/server-sdk/
  - /docs/examples/
  - /docs/examples/client-sdk/
  - /docs/examples/server-sdk/
  - /docs/guides/write-an-agent/
  - /docs/guides/go-client/
  - /docs/reference/agent-api/
---

Robotelos のエージェントは、名前を持ち、編集可能な**ドラフト**を 1 つ持つものです。ドラフトには、使うモデル、プロンプト、ツールとスキル、そして実行できるステップ数が書かれています。作るためにプログラムを書く必要はありません。内容を記述すると、プラットフォームがそれを保存し、公開するときに番号付きの**バージョン**として固定し、そのバージョンを `dev` や `prod` などの**環境**で実行します。

作り方は 3 つあります。どれも同じものを変更するので、1 つで始めて、別の方法で続けられます。

| 方法 | 向いている場面 | 必要なもの |
|---|---|---|
| Web コンソール | クリックしながら、何があるかを見たい | 起動中のコンソールと、サインインするアカウント |
| `robotelos apply -f` を使うコマンドライン | エージェントを Git や CI で管理したい | `robotelos` コマンドと、サインイン済みのコンテキスト |
| MCP サーバー経由の Claude | 必要なことを普通の言葉で伝えたい | Claude Code などの MCP クライアントと、Robotelos MCP サーバー |

{{% alert title="まず見てみたいですか。" color="info" %}}
[コンソールツアー](/tour/#tour-console)をどうぞ。インストール不要で、プロジェクトから正常なロールアウトまでをクリックしながら確認できます。
{{% /alert %}}

## 最初に必要なもの

エージェントは、**モデル**と**プロンプト**を指します。アカウントにまだなければ、先に作ってください。どちらも共有できるので、1 つのプロンプトを多くのエージェントで使えます。

- **モデル:** どの AI モデルを呼び出すか、そして使う認証情報。認証情報はファイルには含めません。Git に残らないよう、別に設定します。
- **プロンプト:** エージェントが最初に受け取る指示です。

ツール(MCP サーバー)とスキルは任意です。エージェントに何かを操作させたいときに追加します。

{{% alert title="すべてがファイル" color="info" %}}
すべてを `robotelos apply -f` で適用するファイルにします。そうすれば、レビューし、Git で管理し、繰り返し実行できます。対象は、エージェント、バージョン、ロールアウト、評価、環境、モデル、プロンプト、スキル、MCP サーバーです。これらの個別の create と update コマンドはエイリアスなしで廃止されました(`mcp-server update` と `mcp-server binding …` は残ります)。ファイルでは名前で参照します。エージェントのファイルはモデル、プロンプト、パーソナリティ、スキル、サブエージェントを名前で指定し、`apply` が各名前を現在のバージョンに解決して表示します。プロンプト、モデル、スキル、MCP サーバー、エージェントの削除は `robotelos delete KIND NAME` で行います。
{{% /alert %}}

## 方法 1: Web コンソール {#way-1-the-web-console}

コンソールは、すべてをフォームで案内します。まず短いツアーをクリックして確認し、そのあと手順に従ってください。スクリーンショットはローカルのインストールから取ったものです。

{{< ui-tour >}}

1. **サインインする。** コンソールを開き、ID プロバイダーで続行します。初回のサインインで個人アカウントが作成されます。チームでは、プロジェクトと呼ぶ共有アカウントを使います。プロジェクトは自分で作成するか、招待を受けて参加します。

   ![コンソールのサインインページ。ID プロバイダーで続行するボタンが 1 つある。](/images/create-agent/1-sign-in.png)

2. **プロジェクトを作成または選択する。** 上部のプロジェクトセレクターに *New Project* があります。以下で作るものはすべて、選択中のプロジェクトに属します。

   ![プロジェクトを設定するダイアログ。プロジェクト名の入力欄がある。](/images/create-agent/2-new-project.png)

3. ***Resources* でモデルとプロンプトを追加する。** モデルでは、プロバイダー、モデル ID、そしてプロバイダーが必要とする場合は認証情報を選びます。プロンプトでは、名前を付けて内容を書きます。プロンプトは、エージェントが最初に受け取る指示です。

   ![AI Models の一覧。モデルが 1 つあり、プロバイダー、モデル ID、ステータスが表示されている。](/images/create-agent/3a-models.png)

   ![Prompts の一覧。サポート用のプロンプトと、そのスコープおよびバージョンが表示されている。](/images/create-agent/3-prompt.png)

4. **エージェントを作成する。** *Agents* で *Create agent* を選びます。5 ステップのウィザードで、アイデンティティ(小文字、数字、ハイフンからなる名前、説明、スコープ、カテゴリ)、モデル、プロンプト、任意のスキルを順に指定し、最後に確認画面が表示されます。

   ![エージェントウィザードの最初のステップ。名前、説明、スコープ、カテゴリの入力欄がある。](/images/create-agent/4-agent-identity.png)

   ![エージェントを保存する前の確認ステップ。](/images/create-agent/5-agent-review.png)

5. **作ったものを確認する。** 保存すると、エージェントは *Instructions* ページで開きます。ここでプロンプトを読んだり変更したりでき、隣のページでスキルやツールを追加できます。コンソールは、エージェントを最初のリリース v1 と一緒に作成します。

   ![作成直後のエージェントページ。プロンプトとリリース v1 が表示されている。](/images/create-agent/6-agent-created.png)

   *Releases* では、各リリースがステータスとダイジェストとともに、作業中のドラフトの隣に並びます。

   ![エージェントのリリース一覧。v1 が現在のリリースとして示されている。](/images/create-agent/7-releases.png)

6. **デプロイする。** *Distribution*、続いて *Deployments* で、各エージェントがどこで動いているかがわかります。新しいエージェントでは、まだ `dev` に何もデプロイされていないと表示され、それを行うコマンドが示されます。デプロイは、コマンドラインと同じく、適用するファイルで行うので、コンソールとコマンドラインは一貫したままです。ロールアウトのファイルについては[エージェントを出荷する](/docs/operate/ship-an-agent/)を参照してください。

   ![dev 環境のデプロイページ。何もデプロイされていないと表示され、ロールアウトファイルを適用するコマンドが示されている。](/images/create-agent/8-deploy-dev.png)

   ロールアウトファイルを適用すると、同じページに、そのリリースがフリート上で同期済みかつ正常であることが表示されます。

   ![ロールアウト後のデプロイボード。リリース v1 が dev で同期済みかつ正常で、本番は未デプロイ。](/images/create-agent/9-deployed-dev.png)

7. **話しかける。** *Agent Playground* は、デプロイ済みのエージェント用のチャットウィンドウです。現在の開発用インストールでは、ここに表示されるエージェントはロールアウトではなくコンソールの設定(`NEXT_PUBLIC_ROBOTELOS_PLAYGROUND_AGENTS`)から取得されるため、新しいエージェントは自動では表示されません。今のところ自分のエージェントと会話するには、[クイックスタート](/docs/getting-started/quickstart/)のように `robotelos-chat` を使ってください。

コンソールには、コントロールプレーン、ID プロバイダー、データベースが必要です。`robotelos dev up` はこれらを手元のマシンで起動します([クイックスタート](/docs/getting-started/quickstart/)を参照)が、コンソール自体は起動しません。リポジトリからコンソールを動かす方法は、`ui/` フォルダーの README に書かれています。まだ 1 つのコマンドでは完了しません。

## 方法 2: コマンドライン {#way-2-the-command-line}

コマンドラインはファイルを扱います。リソースを記述して適用し、読み戻します。

```bash
robotelos apply -f FILE     # create or update what the file describes
robotelos get KIND [NAME]   # read it back, with its status
```

同じファイルを 2 回適用しても何も変わらないので、CI から実行できます。

1. **接続する。** ローカルインスタンスなら、`robotelos dev up` が `dev` という名前の接続を保存して選択します。別のインスタンスには、`robotelos context set NAME --api ADDR --issuer URL --login --use` を実行し、続けて `robotelos login` と `robotelos whoami` を実行します。
2. **アカウントを選ぶ:** `robotelos account use ID`、またはコマンドに `--account ID` を付けます。
3. **モデルとプロンプトがあることを確認する。** どちらもファイルです。モデルには `model.yaml` を書きます。

   ```yaml
   apiVersion: robotelos.io/v1
   kind: Model
   metadata:
     name: main
   spec:
     type: chat
     provider: openai
     providerModelId: gpt-4o
     authStrategy: api_key
   ```

   `type` は必須です。ファイルが状態のすべてなので、省略した任意のフィールドはクリアされます。認証情報用のキーはなく、`authConfig` にもシークレットを入れないでください。`robotelos apply -f model.yaml` を実行すると `model/main created version 1` と表示され、もう一度実行すると `model/main unchanged version 1` と表示されます。続いて、`robotelos model set-credential` で認証情報を設定します(モデル ID は `robotelos model list` にあります)。環境変数またはファイルから渡し、引数には絶対に指定しないでください。`contextWindow` と `maxOutputTokens` は 1 以上でなければなりません。クリアするにはキーを省きます。apply は認証情報に触れないので、その後に何度適用しても認証情報は残ります。次にプロンプトです。`prompt.yaml` を書きます。

   ```yaml
   apiVersion: robotelos.io/v1
   kind: Prompt
   metadata:
     name: support-prompt
   spec:
     type: chat
     content: You answer questions about our product, briefly and politely.
   ```

   続いて `robotelos apply -f prompt.yaml` を実行します。`prompt/support-prompt created version 1` と表示されます。もう一度実行すると `prompt/support-prompt unchanged version 1` と表示されます。ファイルを編集すると、ファイルが優先されます。保存されているプロンプトはファイルの内容になり、`prompt/support-prompt changed: was version 1 (updated_at ...), now version 2` と表示されます。自分だけが見られるプロンプトにするには、`metadata` の下に `scope: personal` を追加します。付けなければ、新しいプロンプトはチームと共有されます。
   エージェントにスキルが必要なら、スキルもファイルです。`skill.yaml` に `apiVersion: robotelos.io/v1`、`kind: Skill`、`metadata.name` を書き、`spec` の下に `description`、`instructions` のテキスト、そして必要なら `tools: [{server: NAME, tool: NAME}]` を書きます。ツールは ID ではなく MCP サーバー名とツール名で指定し、同期済みでなければなりません(`robotelos mcp-server sync-tools`)。一度も同期していないツールは、そのヒントとともに拒否されます。ファイルが状態のすべてなので、省略した `tools` と `examples` のリスト、および `features` オブジェクトはクリアされます。`robotelos apply -f skill.yaml` を実行すると `skill/NAME created version 1` と表示され、変更がなければ `unchanged version 1` と表示されます。apply はスキルの名前を変更せず、チームと個人の間で移動することもありません。

4. **エージェントを記述する。** `support.yaml` のようなファイルに書きます。

   ```yaml
   apiVersion: robotelos.io/v1
   kind: Agent
   metadata:
     name: support
   spec:
     model: main
     prompt: support-prompt
     maxSteps: 20
   ```

   1 行ずつ読んでいきます。`apiVersion` と `kind` は、これがどの種類のリソースかを示します。`metadata.name` はエージェントの名前です。`spec` の下の `model` と `prompt` は名前です。`apply` が各名前を現在のバージョンの ID に解決して保存するため、エージェントが知らないうちに変わることはありません。特定のバージョンに固定したい場合は、バージョン ID も使えます。`maxSteps` は 1 回のターンで許される最大ステップ数です。未知のキーは拒否されるため、タイプミスは何も起きないのではなくエラーになります。
5. **適用する:** `robotelos apply -f support.yaml`。続けて `robotelos get agents` と `robotelos get draft support` で、保存された内容を確認できます。
6. **公開し、ロールアウトして、試す。** 公開は、`AgentRelease` という種類の別のファイルで行います。`dev` へのロールアウトは、`AgentRollout` という種類のファイルです。どちらも[エージェントを出荷する](/docs/operate/ship-an-agent/)にあります。結果と会話するには、[クイックスタート](/docs/getting-started/quickstart/)のように `robotelos-chat` を使ってください。

## 方法 3: Claude に頼む {#way-3-ask-claude}

Robotelos MCP サーバーを使うと、Claude などの MCP クライアントが、普通の言葉でエージェントを管理できます。サーバーはあなたとして動作します。コンソールで許されていることはでき、それ以上のことはできません。

**Claude Code を接続する**(サーバーは既定で `127.0.0.1:8791` で待ち受けます):

```bash
claude mcp add --transport http robotelos http://127.0.0.1:8791/mcp
```

続けて Claude Code で `/mcp` を実行し、サインインします。サインインには ID プロバイダーを使うので、トークンを貼り付ける必要はありません。クライアントは、既定では読み取りのみです。管理者が許可した後にだけ、書き込みができます。

**次に、必要なことを伝えます。** たとえば次のように頼みます。

> Create a support agent called `support-triage` for our team, using our default model and the prompt called `support`. Limit it to 20 steps.

裏側では、Claude がアカウント、モデル、プロンプトを調べてから、エージェントを作成します。同じ会話で続けられます。

> Add the ticket MCP server, but only its search tool.
>
> Show me what changed in the draft.
>
> Make a test version I can try in dev.
>
> Now publish it as a version.

MCP サーバーは、エージェント、プロンプト、スキル、モデル、MCP サーバー、テスト用のペルソナを作成・編集でき、バージョンの公開や、dev 用のプレビューバージョンの作成もできます。バージョンを環境にロールアウトしたり、本番に昇格したりすることは、まだできません。その段階では、コンソールか `robotelos apply -f` を使ってください。Claude と Codex を経由する経路は、すべてのクライアントでエンドツーエンドのテストをまだ行っていないため、粗い部分があるかもしれません。

## 次のステップ

- **まず見る:** [コンソールツアーをクリックして確認する](/tour/#tour-console)。セットアップは不要です。
- **ロールアウトして昇格する:** [ドラフトから本番までエージェントを出荷する](/docs/operate/ship-an-agent/)。
- **用語を理解する:** [エージェント、バージョン、環境](/docs/concepts/agents-and-environments/)。
- **シミュレートした人でテストする:** [最初のシナリオ](/docs/test/first-scenario/)。
- **コマンドを調べる:** [コマンドラインツール](/docs/reference/cli/)。
