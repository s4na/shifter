# Rails の API を Go に移す

[English](native.md) · **日本語** · [ガイド](README.ja.md)

下記の範囲で書いた API には `native to-go` を使えます。Shifter はルートと
`app/` 配下の Ruby ファイルをテキストとして読み、各メソッドを Go の関数に
変換して全ルートにつなぎます。生成したサーバーは Ruby や移植元のアプリを
起動せずに動きます。変換できない宣言があると、出力する前に終了コード 1 で
止まります。部分的に移せる範囲は [project](projects.ja.md) で確認できます。

Rails のソースから[本番環境のルートを選ぶ](routes.ja.md#本番環境のルートを選ぶ)には、`native` の直後に `--production` を指定します。

## 5 経路で試す

[Go、Ruby、Rails、C コンパイラー](development.ja.md)を用意し、リポジトリの
ルートで実行します。SQLite ドライバーが手元になければ、指定した版をダウンロード
します。テストには一時 DB とローカルのサービスを使い、外部には接続しません。
出力先はソースの外に作ります。

```sh
out=$(mktemp -d)
go run ./cmd/shifter native to-go testdata/native "$out/api"
cat "$out/api/shifter-native.json"
(cd "$out/api" && GOWORK=off go mod download github.com/mattn/go-sqlite3)
go test -run '^TestNativeAPI$' ./internal/native
```

`{"format":"shifter-native-v1","target":"to-go","routes":5}` と表示され、
テストが通れば成功です。テストは別の一時ディレクトリに生成し直し、書き込みの拒否や
ロールバックを含む同じ 13 ケースを Rails と Go で確認します。Go では接続の拒否を
確認した後、さらに 2 回リクエストを送り、キャッシュの有無で処理が変わることを調べます。
変換した関数は `actions.go`、ルートは `shifted/routes.json` にあります。
既存のディレクトリは出力先に指定できません。

時計だけを試すには、同じシェルで生成したサーバーを起動します。

```sh
(cd "$out/api" && GOWORK=off GOPROXY=off go run .)
```

別のシェルで次を実行すると `{"hour":2}` が返ります。確認したら Ctrl+C で
サーバーを止めます。

```sh
curl -fsS 'http://127.0.0.1:8080/clock?minute=125'
```

## 実行前の確認

信頼できる合成例と使い捨てのデータを用意し、環境変数を整理してから動かしてください。
生成物にはソース内の値が含まれ、実行中に環境変数も読めます。公開したり、本番用の
認証情報を渡したりしないでください。変換中にサービスへの接続はありません。
生成したサーバーの待ち受け先は `127.0.0.1:8080` です。`SHIFTER_ADDR` で変更できます。

- `SHIFTER_DSN` には、テーブルを用意したテスト用 DB だけを指定します。書き込み
  可能な接続を渡すと更新も有効になります。既定は SQLite です。更新を伴う
  トランザクションには `_txlock=immediate` を使います。MySQL は `-tags mysql`
  でビルドし、`SHIFTER_DRIVER=mysql` を指定します。ビルド時に指定した版の
  ドライバーと依存パッケージを取得することがあります。既存の DB と保存済みの行は移行しません。
- Redis と平文 HTTP には、`SHIFTER_NETWORK` で接続を許可する `host:port` を
  カンマ区切りで指定します。隔離したテスト用ホストを使い、アプリの URL 用の
  環境変数も別途設定します。Redis は GET と SETEX、HTTP は POST に対応します。
  リダイレクトは追いません。この設定は DB 接続には適用されません。
- ルーター、継承したフィルター、エラー時の処理、SQL、応答本文に目を通します。
  アクセス拒否、繰り返しの更新、保存値、サービス停止時の挙動を試してください。
  生成やビルドに成功しただけでは動作の一致は分かりません。

## 対応範囲

静的なルート、固定の Rack 応答、`ActionController::API` を継承した引数なしの
公開アクションを扱います。事前処理とその除外、例外処理、JSON とテキストの応答、
平坦なクエリとパス変数、ヘッダー、上限付きの本文読み取りの一部に対応します。
本文は直接読むか、後述の JSON パラメーターを使います。呼び出し先の型が動的に決まる場合はリクエスト時に
検査します。処理できない例外や応答の欠落は 500 になります。トランザクションの
外で済ませた更新は残ることがあります。

API コントローラーでは、先頭で `extend ActiveSupport::Concern` を宣言した
モジュールを名前で指定して `include` できます。インスタンスメソッドに加え、
`included` ブロックを 1 つまで使えます。ブロック内では `before_action`、
`skip_before_action`、`rescue_from` の一部に対応します。依存先を先に取り込み、
複数の `include` は記述順に処理します。`include A, B` とまとめて書くと B が先です。
親クラスや別の依存先が取り込んだモジュールの処理は重複して登録しません。
取り込む名前が実行時に決まる場合や、循環参照、メソッド名の重複、モジュール内の
クラスメソッドや定数の定義がある場合は生成を止めます。どの API コントローラーも
取り込まない Concern がある場合も同じです。

配列の `items[index]` は 1 要素を、`items[start, length]` は指定した範囲を新しい
配列に入れて返します。中のオブジェクトは共有します。負の開始位置は末尾から数えます。
開始位置が配列の長さと同じなら空の配列、範囲外や長さが負なら `nil` を返します。
整数を渡した `slice` も同じ動作です。

モデルは単一の主キー、直接の関連、1 段の結合、1 列の昇順、検索と集計の一部、
トランザクション、更新、挿入、更新列を指定した upsert、条件付き削除に対応します。
`insert` と `upsert` は挿入した行を返しません。整数は符号付き 64 ビット、正規表現は Go の構文を使います。
リクエスト本文とサービスの応答は 1 回の読み取りにつき 8 MiB までです。

挿入時に `created_at`、`created_on`、`updated_at`、`updated_on` があり、値を
指定していなければ自動で日時を入れます。`update!` や、競合した upsert で保存値が
変わったときも更新日時を入れます。DB と接続には UTC を使ってください。
日付と日時は文字列で読み取ります。Rails の日時演算や独自の時刻設定には未対応です。
`id: false` の表に通常列の `id` がある場合はスキーマの生成を止めます。

起動設定、ミドルウェア、初期化処理、セッション、ビュー、バックグラウンドジョブ、
マイグレーション、デプロイ設定は移植の対象外です。独自の命名規則、入れ子の
フォーム項目、パラメーターの自動ラッピング、不正な URL、フレームワークのエラー、
DB 固有の型変換では動作が変わることがあります。

## 使い捨ての SQLite データベースを作る

`db/schema.rb` があれば、対応する宣言を `schema.sql` に変換し、Go プログラムに
埋め込みます。先に内容を確認してください。未対応の宣言や制約があれば生成を止めます。
新しい非公開ディレクトリで試します。ダウンロードの行で SQLite ドライバーを
取得することがあります。外部キーが有効な SQLite 3.33 以降を使ってください。

```sh
out=$(mktemp -d)
go run ./cmd/shifter native to-go testdata/native-schema "$out/api"
(cd "$out/api" && GOWORK=off go mod download github.com/mattn/go-sqlite3)
(cd "$out/api" && GOWORK=off GOPROXY=off go run . init-sqlite bins.db)
go test -run '^TestNativeSchema$' ./internal/native
```

初期化は終了コード 0 で終わり、空のテーブルが 2 個ある DB ができます。
テストは別の DB で一意制約、外部キー、既定値、リクエストを繰り返した結果を検査します。
ハードリンクが使える環境で、自分だけが書き込めるディレクトリを使ってください。
初期化を終えて DB を閉じてから、新しいパスに配置します。既存のファイルや
シンボリックリンク、SQLite の補助ファイル（`-wal`、`-shm`、`-journal`）があると停止します。
同じシェルで API を起動するには次を実行します。停止は Ctrl+C です。

```sh
(cd "$out/api" && SHIFTER_DSN='file:bins.db?mode=rw&_foreign_keys=on&_txlock=immediate' GOWORK=off GOPROXY=off go run .)
```

テーブル、列、インデックス、外部キーをリテラルで宣言する形式の一部に対応します。
テーブルを削除したり、保存済みの行、Rails の移行履歴、稼働中の DB をコピーしたり
しません。作成した DB への更新は実際に保存されます。スキーマを生成したアプリで
SQLite に接続する場合は外部キーを有効にしてください。列を作成できる型とモデルで
読み書きできる値の範囲には違いがあります。

モデルは `primary_abstract_class` または `self.abstract_class = true` を宣言する
単純な抽象クラスを介して継承できます。同じ名前空間のクラスを複数ファイルに分ける
書き方にも対応します。API が参照していないジョブ、メーラー、チャンネルがあっても、
対応する宣言なら API を移せます。これらのサービスは宣言を確認するだけで生成しません。
API から参照すると生成を止めます。

## JSON で書き込む API を試す

この例では `stamp` キーがある JSON オブジェクトを送ります。コントローラーは
`params.require(:stamp).permit(:shade)` で色の値だけを取り出します。
この指定ではリクエストから主キーや枚数を変更できません。必須オブジェクトが
ない場合や空の場合は `ActionController::ParameterMissing` が発生します。
キーは文字列かシンボルのリテラルで指定します。ルートのキーを補う機能、配列、
入れ子の permit、本文の直接読み取りとの併用には未対応です。キーが重複した場合は
パス、クエリ、JSON 本文の順に優先します。

`create!` は採番したキーと既定値を含むレコードを返します。`destroy!` は取り出した
1 行を削除します。どちらもモデルの指定と一致する整数の主キーが 1 つ必要です。
レコードを直接 JSON で返すと列がすべて含まれます。公開する列は `slice` で
選んでください。独自のシリアライズには対応しません。
`RETURNING` を使うため SQLite は 3.35 以降を使ってください。モデルのコールバック、
独自の属性設定メソッド、バリデーションには未対応です。
テーブル名や主キーは `self.table_name` や `self.primary_key` にリテラルを代入して
指定します。生成した SQL は登録済みのテーブル名と主キーを直接使うので、
これらのメソッドを独自に定義している場合は変換を止めます。

```sh
out=$(mktemp -d)
go run ./cmd/shifter native to-go testdata/native-crud "$out/api"
(cd "$out/api" && GOWORK=off go mod download github.com/mattn/go-sqlite3)
go test -run '^TestNativeCRUD$' ./internal/native
```

テストでは Rails と生成した Go の両方に同じ 13 件を送ります。未許可の列の指定や
削除の再試行を含め、毎回のステータス、応答本文、保存済みの全行を検査します。
