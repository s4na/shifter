# 開発環境を用意してテストを実行する

[English](development.md) · **日本語** · [ガイド一覧](README.ja.md)

64 ビットの環境で Go 1.26 以降と Ruby 3.3 以降を用意します。コマンドはリポジトリのルートで実行してください。
[関数の例](functions.ja.md)では Ruby の構文解析に Ripper を使うので、Rails は不要です。

## Web アプリとデータベースの例を準備する

隔離した Ruby 環境に次の gem をインストールします。この手順ではパッケージをダウンロードします。
Railties と一緒に Action Pack が入ります。Rails コードの解析には Ruby の Prism も必要です。

```sh
gem install 'railties:~> 8.1.0' 'activerecord:~> 8.1.0' 'sqlite3:~> 2.0' 'json:~> 3.3.2' 'jbuilder:2.15.1' --no-document
```

[照明のデモ](../demo/README.ja.md)と[生成した Go サーバー](applications.ja.md)で SQLite ドライバーをビルドするには、cgo と C コンパイラーが必要です。
ドライバーを取得するタイミングは各ガイドで説明しています。Shifter 本体の Go モジュールにはドライバーへの依存はありません。

## コマンドを選ぶ

| 入力 | コマンド | 出力 |
| --- | --- | --- |
| 関数を書いたファイル | `to-ruby` または `to-go` | 変換したソースを標準出力に表示 |
| 数値を受け取る GET API のディレクトリ | `to-rails` または `to-go` | 新しいディレクトリにファイルを生成 |
| Rails アプリ | `app to-go` | レポートまたは Go サーバー |
| 変換前のサーバー | [`native --audit`](native.ja.md#出力前に変換が止まる箇所を調べる) | 変換が止まる箇所を示す JSON |
| Rails のスキーマ | [`schema to-sqlite`](native.ja.md#スキーマだけを変換する) | 新しい DB を作る SQL |
| Rails の API | [`native to-go`](native.ja.md) | 各ルートの処理を含む Go サーバー |
| Go の ServeMux | [`native to-rails`](native-rails.ja.md) | ハンドラーとその依存処理を含む Rails API |
| Go の HTTP パッケージ | `app to-rails` | レポートまたは Rails の API |
| Rails の Jbuilder | [`views to-go`](views.ja.md) | レポートまたは JSON を組み立てる Go コード |
| Rails の Strong Parameters | `params to-go` | レポートまたは JSON の入力項目を絞り込む Go コード |
| Rails の関連先の読み取り | `associations to-go` | レポートまたは SQLite を読む Go コード |
| Rails の HTTP 応答 | [`responses to-go`](responses.ja.md#rails-の応答を-go-で使う) | レポートまたは個別に呼び出せる Go の応答 |
| Go の HTTP 応答 | [`responses to-rails`](responses.ja.md) | レポートまたは個別に呼び出せる Rack の応答 |
| Rails または Go のプロジェクト | [`project`](projects.ja.md) に `to-go` または `to-rails` を続ける | レポートまたはライブラリ付きの編集可能なサーバー |
| Go の SQLite 書き込み | `mutations to-rails` | レポートまたは Ruby のアダプター |
| ルートの宣言、スキーマ、検索処理のいずれか | `routes`、`records`、`queries` のいずれかに `to-go` または `to-rails` を続ける | レポートまたは選んだ処理のコード |

各コマンドの前に `go run ./cmd/shifter` を付けます。
`app`、`views`、`params`、`associations`、`routes`、`records`、`mutations`、`responses`、`project`、`queries` で入力だけを指定すると、JSON のレポートが表示されます。
解析に成功すると、`issues` に注意点が残っていても終了コードは **0** です。先にレポートを確認してください。

存在しないディレクトリを出力先として追加するとファイルを生成します。
通常、要確認の箇所があると生成を中止します。内容を確認して一部の結果を使う場合は、コマンド名の直後に `--partial` を付け、出力先を指定します。
ルートを省くとリクエストを受け取る処理が変わる場合があります。先に[ルートの制約](routes.ja.md)を確認してください。
CLI はエラーのときに標準エラー出力に原因を表示し、終了コード **1** を返します。

## テストを実行する

テストでは信頼できるサンプルと合成データを使います。
手元の `origin/main` を最新にし、変更に関係するテストを実行します。
たとえば関数の変換なら `go test -run '^TestRoundTrip$' .` を使います。
`make lint BASE=origin/main` は日英のガイドを検査し、[モジュールの大きさと依存関係](modules.ja.md)を分岐元と比較します。
Git、Make、Go、Ruby があれば、検査はオフラインで実行できます。

同じ目的の実装、テスト、ガイドは 1 本の PR にまとめ、確認済みのコミットを一緒にプッシュします。
ドラフトの検査はレビュー可能になってから始まります。更新すると、同じ PR で実行中の同じワークフローは停止します。
Markdown だけの変更ではガイドを検査します。変換処理を変えると、両方の Ruby でテストとデモを実行し、
Go の静的検査とビルドは 1 回ずつ行います。

全体の検証は GitHub Actions に任せます。失敗の原因を調べるときは、次のうち必要なコマンドだけを選びます。
実行環境が一時的に不調な場合は、失敗したジョブだけを再実行します。

テストの前に、[Rails API の自動変換](native.ja.md)で使う SQLite ドライバーを取得します。CI でも同じドライバーをテストとデモで共用します。

```sh
(cd demo/go && go mod download github.com/mattn/go-sqlite3)
go test -count=1 -v ./...
go vet ./...
go build ./...
make lint BASE=origin/main
```

[関数のテスト](functions.ja.md)は Go → Ruby → Go と Ruby → Go → Ruby を扱います。
[HTTP のテスト](http.ja.md)では Go → Rails → Go と Rails → Go → Rails を試します。
いずれも言語ごとに手書きのサンプルから始め、3 段階すべてで実行結果と期待値を比べます。
デモでの失敗を再現するには、[デモの手順](../demo/README.ja.md)を確認してください。

## 判定処理の抜けをテストで検出できるか確かめる

上記の gem をインストールしたら、次のコマンドでミューテーションテストを実行できます。
CI では Ruby 3.3 で 1 回実行します。最初に、一時的な Go モジュールを使って検出の仕組み自体をテストします。
さらに判定器のコピーから、見逃し、想定した失敗メッセージ、指定したテスト名、異常終了を見分ける条件を一つずつ外します。
判定器のテストで誤判定を検出できない場合もコマンドは失敗します。

```sh
make check-mutations
```

各テストが元のコードで通ることを確かめてから、一時ファイルで条件を 1 か所だけ変えます。
Go は `-overlay` で一時ファイルを読み込むので、作業中のコードは変わりません。
数値のパスパラメーター、`action_name` の上書き、接頭辞付きのパスパラメーターと書き込み時の引数名の衝突を調べます。
埋め込みテンプレートの合計サイズの上限と、解析エラーを判定する条件に含まれる副作用も検査します。
診断結果から失敗したアクションを消す変更や、スキーマの出力を空にする変更も試します。
必須キーワードの不足や未対応の `case` のパターンを見逃す変更も検査します。

すべてに `killed` と表示されれば、テストが想定した箇所で失敗し、変更を検出できています。
`survived` は変更してもテストが通ったことを示します。
`invalid_` で始まる結果は、変更箇所を 1 つに絞れない、元のコードでテストが通らない、想定した失敗を確認できないなどの場合に表示されます。
テストの欠落やスキップ、異常終了、ビルドエラーも含みます。
`survived` や `invalid_` が 1 件でもあればコマンドは失敗します。
対象を増やすには、[変更の一覧](../scripts/check_mutations.rb)に置き換えるコード、テスト名、想定する失敗のメッセージを追加します。

## アプリの情報を守る

解析中はアプリを起動せず、ローカルで入力を読みます。生成したコードに元の SQL、名前、値が含まれることがあります。
入力、生成物、レポートは非公開で保管してください。実行する前に生成物を確認します。
読み取りの例では隔離したテストデータと読み取り専用の接続を使います。
[書き込みの例](mutations.ja.md)では使い捨ての DB でトランザクションを開き、ロールバック後の値も確認します。

[コントリビューションのルール（英語）](../AGENTS.md)に従い、両言語の説明を読み比べ、変更した例を再実行してください。
ビルドに成功しても、リクエストの処理結果が意図どおりとは限りません。
