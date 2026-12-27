# Go の HTTP API を Rails に移す

[English](native-rails.md) · **日本語** · [ガイド](README.ja.md)

`native to-rails` は Go の HTTP ハンドラーを組み立てる関数を Rails の API に
変換します。Go のモジュールをインストールしたり、移植元を起動したりせずに解析し、
Ruby のメソッドとクロージャー、ルート、Rack の起動ファイル、外部接続の処理を
生成します。生成物の実行に Go は不要です。

## 3 経路で試す

[開発環境](development.ja.md)を用意し、リポジトリのルートで実行します。
Go の合成例に必要な SQLite ドライバーがなければ指定した版をダウンロードします。
生成した Rails アプリは sqlite3 gem を使います。

```sh
out=$(mktemp -d)
go run ./cmd/shifter native to-rails testdata/native-go "$out/api"
cat "$out/api/shifter-native.json"
(cd testdata/native-go && GOWORK=off go mod download github.com/mattn/go-sqlite3)
go test -run '^TestNativeRails$' ./internal/gorails
```

`{"format":"shifter-native-v1","target":"to-rails","routes":3}` と表示されます。
テストでは別の場所に生成し直し、Go の合成例と生成した Rails に同じ 11 件の
リクエストを送ります。アクセス拒否、不正な JSON、整数のオーバーフロー、
SQLite の読み取りを含め、ステータスと本文を検査します。次は DB を使わない経路を試します。

```sh
(cd "$out/api" && ruby -rrack/mock -r./config/environment -e 'puts Rack::MockRequest.new(Rails.application).get("/squares/8", "HTTP_HOST" => "localhost").body')
```

`{"area":64}` と表示され、サーバーは起動したままになりません。ローカルで待ち受けるには、
生成物を確認し、隔離した環境で生成した Gemfile の依存をインストールします。
Rackup と Puma を用意し、出力先で `bundle exec rackup --host 127.0.0.1` を実行します。
停止は Ctrl+C です。gem の取得にはネットワーク接続が必要です。入力と出力は非公開で保管してください。

## 入口を確認する

ホストのビルド条件で選んだ単一の Go パッケージを使います。引数のない関数で
ServeMux を 1 個作り、そのまま返します。単純な `main` でハンドラーを登録して
mux を `ListenAndServe` に渡す形にも対応します。別に `main` がある場合は、
その末尾で `ListenAndServe` を直接呼ぶか、`log.Fatal` で囲んで呼びます。

- メソッドとパスには定数を使います。`http.MethodGet + " /paint/{pigment}"`
  のように組み立てたパターンにも対応します。
- 登録用の関数やメソッドには、新しく作った `*http.ServeMux` だけを渡せます。
  `e := &Easel{mux: http.NewServeMux()}` のように、mux だけを持つ構造体を作ることも
  できます。この構造体のメソッドからフィールドの mux に経路を登録したり、引数なしで
  別の登録用メソッドを呼んだりできます。最後に `e.mux` を返します。
- 登録用の関数やメソッドは順番に 1 回ずつ呼びます。処理は経路の登録とほかの
  登録用関数の呼び出しに限ります。条件分岐や起動時の状態変更には対応しません。
  ハンドラーには複数のラッパーを重ねられます。各ラッパーはクロージャーを直接返すか、
  `http.HandlerFunc` に変換して返します。クロージャー内で引数の値を変更しないでください。

`GET /{piece...}` のような直下のワイルドカードは `/` にも一致し、値は空文字になります。
曖昧なパターン、独自ルーター、サーバー変数の別名、コンテキストのコールバック、
複数の DB 接続フィールドを持つレシーバーは対象外です。未対応の宣言がある場合や、
ハンドラーの受け渡しを確認できない場合は終了コード 1 で止まります。
ソースの外にある新規ディレクトリを出力先に指定してください。

`config/routes.rb`、`lib/actions.rb`、`routes.json` を確認します。
生成したプログラムはすべての経路名と登録順を確認してから処理を呼び出します。
リクエストごとに状態を作り直すため、認証、途中の終了、DB のコミット、
外部サービスの失敗がどう影響するかを試してください。実行時に未対応の操作が見つかると
500 を返すことがあります。トランザクション外で行った更新は残る場合があります。
生成の成功だけでは、移植元や生成物の動作が正しいかは分かりません。

## テスト用の接続先を用意する

生成したサーバーはハンドラーを組み立てるメソッドのレシーバーに各フィールドを設定します。
文字列フィールドには、`SHIFTER_FIELD_` に元の Go のフィールド名をそのままつなげた
環境変数で空でない値を渡します。たとえば `baseURL` は `SHIFTER_FIELD_baseURL` を
読みます。未設定ならリクエストの処理を止めます。認証情報をソースやログに残さないでください。

- テーブルを用意した使い捨ての SQLite ファイルのパスを `SHIFTER_DATABASE` で指定します。
  書き込み権限がある接続では更新も有効です。MySQL を試す場合は mysql2 gem を追加し、
  `SHIFTER_DRIVER=mysql`、`SHIFTER_DATABASE`、`SHIFTER_DB_HOST`、`SHIFTER_DB_USER` を指定します。
  必要なら `SHIFTER_DB_PASSWORD` と `SHIFTER_DB_PORT`（既定は 3306）も設定します。
- Redis には `SHIFTER_REDIS_URL` を使います。HTTP、Redis、MySQL で接続を許可する
  `host:port` を `SHIFTER_NETWORK` にカンマ区切りで設定します。隔離したテスト用
  サービスだけを指定してください。HTTP のリダイレクトは追いません。外部の応答本文は 4 MiB までです。
- database/sql、Redis の GET と SET、net/http の一部に対応します。SQL の方言、
  一意制約、期限、呼び出し順、再試行は個別に確認してください。DB、設定、
  起動時の副作用は自動移行しません。

## 制限

生成したサーバーが一度に読み取るリクエスト本文は 8 MiB までです。同じ
`io.LimitReader` を複数回読むときは、合計のバイト数に上限が適用されます。
JSON は最初の `Decode` で上限内の入力をまとめて読み、呼び出しごとに 1 個ずつ
値を返します。本文が `http.MaxBytesReader` の上限を超える場合は、先頭の値が
上限内に収まっていてもエラーを返します。Go で逐次読み取る場合は、エラーの前に
先頭の値を取得できることがあります。

Go の文、構造体、スライス、マップ、クロージャー、複数の戻り値、defer、JSON タグ、
パッケージ関数の一部に対応します。対応する `for` ループでは Go 1.22 以降と同様に、
`:=` で宣言したループ変数を繰り返しごとに作り、クロージャーはその回の変数を参照します。
ループの外で宣言した変数に代入する場合は同じ変数を共有します。
入力のモジュールが指定する古い言語バージョンには切り替えません。
整数は既定で 64 ビットです。型の検査は対応範囲に限ります。
型アサーション、ポインターの同一性、スライスの共有、書式指定、重複ヘッダー、不正な URL、
エラー応答で差が出ることがあります。独自ルーター、パッケージの初期化、変更可能な
パッケージ変数、並行処理、WebSocket、任意のミドルウェアは対象外です。
部分的な変換には [project](projects.ja.md) を使えます。
