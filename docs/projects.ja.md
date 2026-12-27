# アプリを部分ごとに移植する

[English](projects.md) · **日本語** · [ガイド一覧](README.ja.md)

`project` は編集できるサーバーと、対応する処理ごとのライブラリを生成します。
元の言語に戻す場合は [app](applications.ja.md) を使います。手を加えるためのプロジェクトは自動で逆変換できません。

Rails のソースから[本番環境のルートを選ぶ](routes.ja.md#本番環境のルートを選ぶ)には、`project` の直後に `--production` を指定します。

## 両方向で試す

[開発環境](development.ja.md)と C コンパイラーを用意してください。
初回のビルドで Go の SQLite ドライバーをダウンロードすることがあります。
生成したコードは実行前に確認します。ここでは照明のサンプルを使います。

```sh
out=$(mktemp -d)
go build -o "$out/shifter" ./cmd/shifter
"$out/shifter" project to-go demo/rails
"$out/shifter" project to-go demo/rails "$out/server"
(cd "$out/server" && go build ./...)
"$out/shifter" project --schema demo/go/schema.sql to-rails demo/go "$out/api"
(cd "$out/api" && ruby -r ./parts -e 'puts ShiftedRecords, ShiftedQueries')
```

どちらの向きでも 2 件の処理を変換できます。Go のビルドではサーバーと `parts/` 以下のライブラリを確認します。
最後のコマンドで `ShiftedRecords`、`ShiftedQueries` と表示されます。
使い捨ての DB を用意して起動する方法は[サーバーのガイド](applications.ja.md)を参照してください。

## 編集前にファイルを再生成して確かめる

`reproduce-shifter-project` が使える版の [Equivalence](https://github.com/s4na/equivalence/blob/main/docs/shifter.ja.md)
を用意し、`equiv` にパスを通してください。[デモの環境を準備](../demo/README.ja.md)し、信頼できる Ruby を使って
リポジトリのルートから次のコマンドを実行します。

```sh
out=$(mktemp -d)
go build -o "$out/shifter" ./cmd/shifter
"$out/shifter" project --partial to-go demo/action_flow "$out/server"
equiv reproduce-shifter-project --shifter "$out/shifter" \
  --ruby "$(ruby -rrbconfig -e 'puts RbConfig.ruby')" \
  --root "$out/server" --source demo/action_flow --json "$out/files.json"
```

処理全体を移せたのは **2 経路中 0 件** と表示され、続いて `reproduced 19` と表示されます。
これは Equivalence が同じ 19 ファイルを再生成できたという意味です。
ファイルを編集、追加、削除すると `unknown 0` となり、終了コードは 2 です。
どちらのコマンドも元のアプリは起動しません。出力は入力元の外に置き、非公開で保管してください。

どちらの経路にも認可、データの取得、セッションの処理が必要です。
[2 つの経路をつなぐ例](rails-flows.ja.md#2-つの経路をつないで応答を比べる)で
不足する処理を補い、応答を比べられます。

## 各経路に処理が割り当てられたか確かめる

`flow_routes` を表示できる版の Equivalence を用意します。
先ほどの `equiv` コマンドに `--require-endpoints` を加えると、
`unknown 19 endpoints 0/2 flow_routes 2 remaining 0` と表示され、終了コードは 2 です。
19 ファイルが一致し、2 経路とも処理順を生成できました。
`remaining` が 0 でも、この 2 経路には手書きの処理が必要です。
次はレコードを保存する API で試します。

```sh
out=$(mktemp -d)
go build -o "$out/shifter" ./cmd/shifter
"$out/shifter" project to-go demo/writes "$out/server"
equiv reproduce-shifter-project --shifter "$out/shifter" \
  --ruby "$(ruby -rrbconfig -e 'puts RbConfig.ruby')" \
  --root "$out/server" --source demo/writes \
  --require-endpoints --json "$out/coverage.json"
```

`reproduced 12 endpoints 6/6` と表示され、終了コードは 0 です。
12 ファイルが一致し、登録された 6 経路すべてに生成した処理が割り当てられています。
手書きの処理が必要な経路やアプリの要確認事項が残っていると、結果は `unknown` です。

JSON の `coverage` で内訳を確認できます。

- `manual` は手作業が必要な登録の総数です。処理順の計画がある場合、
  そのうち計画を 1 つに特定できた件数を `flow_routes`、
  特定できなかった件数を `remaining` に示します。
- 複数の経路が同じパターンになると、重複したパターンの数と該当する登録数を表示します。
  その登録は `flow_routes` に含めず、結果は `unknown` になります。
  経路表が食い違う場合は集計できないことがあります。

元の経路をすべて見つけたか、処理の結果が同じかは、この検査では分かりません。
[書き込みのデモ](applications.ja.md#レコードを作成更新削除する)で 3 段階の HTTP 応答と保存後の行を比較できます。

## 先にレポートを読む

出力先を省くと JSON を表示します。`application.routes`、`application.endpoints`、`application.issues` を一緒に確認します。
処理全体を移せたものだけが `endpoints` に入ります。`parts` には各部の変換件数、要確認の件数、調査結果が入ります。
一つの問題が複数の箇所に影響することがあるため、件数は合算しません。

- Rails はアプリのルートを指定します。標準のスキーマ、モデル、コントローラーを探し、[レコード](records.ja.md)、[検索](queries.ja.md)、[関連の読み取り](associations.ja.md)、[入力フィルター](parameters.ja.md)を生成します。
  サーバーの解析で要確認の箇所が見つかると、コントローラーから[個別の応答](responses.ja.md#rails-の応答を-go-で使う)も探します。
  `example.invalid/translated/parts/responses` をインポートし、元の条件判定や副作用を移した後で、ハンドラーから応答を選んで呼び出します。
  未実装の経路は `parts.flows` も確認します。[Rails のアクション](rails-flows.ja.md)の分岐の順番を保ちながら、残りの処理を自分でつなげます。
  継承元を含むコールバックの登録順と未解決の箇所は `parts.callbacks` にあります。
- `app/views` があれば、[Jbuilder の JSON 出力](views.ja.md)も調べます。
- Go は HTTP パッケージを指定します。`to-rails` の前に `--sql-root DIR` を付けると、単独で使える検索や[書き込み](mutations.ja.md)を別のパッケージから取り出せます。
  サーバーの解析で要確認の箇所が見つかると、`--table` を指定した場合を除き、HTTP パッケージから[個別の応答](responses.ja.md)も探します。
  変換済みの経路の応答が含まれることもあります。呼び出す前に、前後の条件判定や副作用を移してください。ルートには自動で接続しません。
  条件分岐がある場合は、接続前に[分岐と必要なフック](flows.ja.md)を確認してください。
  [パスの値や整数への変換結果](path-inputs.ja.md)を、確認済みのデータベース操作など後続のフックで再利用できます。
  SQLite のテーブル定義を渡すときは `--schema FILE` で通常のファイルを指定します。
  `--sql-root` で[SQL 操作の呼び出し](sql-links.ja.md)をたどり、パスの値から引数を組み立てたり、
  検索結果の参照先を確認したりできます。各操作は明示的に接続してください。
- Go の[ルート表](routes.ja.md)を使う場合は `--table NAME` を指定します。通常のルート登録の検出をこの表で置き換えます。各項目に処理を接続してください。
- 任意の入力がない場合はその部分を省きます。変換できる操作がない場合はライブラリを生成せず、要確認の箇所をレポートに残します。

## 残りの処理を接続する

新規ディレクトリを指定すると、サーバー、`parts/`、`shifter-project.json` を保存します。
元アプリの情報を含むため、ディレクトリ全体を非公開で保管します。エラーの終了コードは **1** です。
調査は要確認箇所があっても **0** で終了します。生成は要確認箇所があると止まります。
確認後に一部だけを出力するときは `project` の後に `--partial` を付けてください。
ルートは 1 件以上必要です。処理全体を移せた件数が 0 件でも出力できます。
ルートの省略によって別の処理が呼ばれる場合があります。使う前に登録順を確認します。

未移植のルートは処理を接続するまで **501** を返します。レポートにある元の HTTP メソッド、パスのパターン、呼び出し先の組を使います。

- Go は `handlers.go` の `handlers` に `Binding` と `http.Handler` を追加します。
  `parts/flows` があれば、代わりに `actions` に[フックを登録](rails-flows.ja.md#確認した経路に接続する)できます。1 経路につき 1 回だけ登録してください。
  ライブラリのインポート先は `example.invalid/translated/parts/` に各部の名前を続けたものです。
- Rails は `config/handlers.rb` で 3 要素のキーに Rack アプリを割り当てます。生成されたライブラリを使うには、プロジェクト直下の `parts.rb` があれば読み込みます。Active Record の接続先とトランザクションは明示的に設定します。

未移植の処理には認可、ミドルウェア、例外処理、副作用を実装してください。各ライブラリは操作単位で使えます。
元の条件を確認してから公開ルートに接続し、隔離したテスト環境で応答と保存結果を比べてください。
