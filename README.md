# Shifter

Shifter は Go と Ruby の関数、Go と Rails の GET API を双方向に変換します。変換したコードを読み直して元の言語に戻し、途中のコードも実行して結果を比べます。

既存の Web アプリからは、[ルートを Go と Rails の間で移せます](ROUTES.md)。SQLite の[レコードの取得](RECORDS.md)と[検索処理](QUERIES.md)も移せます。処理本体の変換は、以下の関数と GET API の形式に対応しています。

[SQLite の書き込み処理を Go から Rails に移せます](MUTATIONS.md)。生成した処理は、トランザクション内で書き込みを明示的に許可して呼び出します。

[SQLite を読む Web アプリの移植例](demo/README.md) では、実際に生成した3つの処理を手書きのハンドラーにつなぎ、両言語で同じリクエストを試せます。

[Rails と Go の間で HTTP サーバーを変換する](APPLICATIONS.md) 手順では、SQLite の検索や 404 の分岐を含むハンドラーも自動で変換できます。

## 4通りの往復を試す

- [x] 関数の計算結果を確かめる
  - [x] Go → Ruby → Go
  - [x] Ruby → Go → Ruby
- [x] GET リクエストに対する HTTP ステータスと JSON を確かめる
  - [x] Go → Rails → Go
  - [x] Rails → Go → Rails

どちらの言語からも手書きのサンプルで始めます。元のコード、中間コード、元の言語に戻したコードに同じ入力を渡し、3つとも期待値と一致するか確かめます。

64 ビット環境で Go 1.26 以降と Ruby 3.3 以降を用意してください。HTTP テストには Rails の Railties と Action Pack を使います。リポジトリのルートで次を実行します。

```sh
gem install 'railties:~> 8.1.0' 'activerecord:~> 8.1.0' 'sqlite3:~> 2.0' --no-document
go test -count=1 -v ./...
```

## 関数を試す

関数だけなら Rails は不要です。Ruby の構文解析には標準ライブラリの Ripper を使います。

```sh
go test -v -count=1 -run '^TestRoundTrip$' .
```

[Go](testdata/go/numbers.go) と [Ruby](testdata/ruby/numbers.rb) から始めて、負数、ゼロ、条件の境界を含む6通りで、計算と真偽値を確かめます。例えば 5 を渡すと、どの段階でも scale は 21、active は true、price は 10 を返します。

生成したコードを読むには、変換結果を新しいディレクトリに保存します。

```sh
out=$(mktemp -d)
go run ./cmd/shifter to-ruby testdata/go/numbers.go > "$out/numbers.rb"
go run ./cmd/shifter to-go "$out/numbers.rb" > "$out/restored.go"

go run ./cmd/shifter to-go testdata/ruby/numbers.rb > "$out/numbers.go"
go run ./cmd/shifter to-ruby "$out/numbers.go" > "$out/restored.rb"
cat "$out/restored.go" "$out/restored.rb"
```

Go からは `github.com/s4na/shifter` の `ToRuby` と `ToGo` にソースを `[]byte` で渡します。どちらも変換後の `[]byte` とエラーを返します。変換時に入力コードは実行されません。

### 対応範囲

- Go は `package main` の関数、Ruby はトップレベルのメソッドを扱います。名前は英小文字で始め、両言語の予約語を避けてください。
- 引数は整数1つ、戻り値は整数か真偽値です。Go では `int` と `bool` を使います。
- 10進整数、加減乗算、比較、`!`、`&&`、`||` と、各分岐で値を返す1段の `if` と `else` に対応します。
- 入力と途中の計算結果がすべて Go の `int` に収まる範囲で使ってください。オーバーフローは検出しません。
- 負数で結果が異なる除算や剰余、関数呼び出し、代入など、対象外の式はエラーになります。コメントや書式は保存されません。

テストで確かめられるのは実行した入力の範囲です。

## GET API を試す

```sh
go test -count=1 -v -run '^TestHTTPRoundTrip$' ./cmd/shifter
```

Go では `httptest` でルーターを呼び、Rails では `Rack::MockRequest` で Rails アプリにリクエストを渡します。サーバーの起動やデータベースは不要です。各段階で11通りのステータスと本文を確かめます。本文の末尾の改行は比較から除きます。

| リクエストの例 | ステータス | 本文 |
| --- | --- | --- |
| `GET /scale/-3` | 200 | `{"value":-3}` |
| `GET /step/4` | 200 | `{"active":false}` |
| `GET /step/5` | 200 | `{"active":true}` |
| `GET /scale/2147483648` | 400 | `invalid number` |
| `GET /step/5x` | 400 | `invalid number` |

API の変換では、入力と新しい出力先をディレクトリで指定します。既存の出力先には書き込みません。

```sh
out=$(mktemp -d)
go run ./cmd/shifter to-rails testdata/http-go "$out/rails"
go run ./cmd/shifter to-go "$out/rails" "$out/restored-go"

go run ./cmd/shifter to-go testdata/rails "$out/go"
go run ./cmd/shifter to-rails "$out/go" "$out/restored-rails"
```

### 対応範囲

[Go の main.go](testdata/http-go/main.go) と [Rails のルート](testdata/rails/config/routes.rb)・[コントローラー](testdata/rails/app/controllers/numbers_controller.rb) が変換対象の書き方です。

- `GET /名前/:n` で符号付き32ビットの10進整数を受け取ります。計算が符号付き64ビットに収まる範囲で使ってください。
- パスの名前、JSON のキー、`n` を使った計算式や比較式を変更できます。応答は整数か真偽値を1つ含む JSON です。パスの名前は英小文字で始め、続きには英小文字、数字、アンダースコアを使います。
- 整数以外のパスの解釈はフレームワークによって異なります。例えば `GET /scale/.5` は Rails ではルートに一致せず 404、Go では整数への変換に失敗して 400 になります。
- 入力チェックや登録順はサンプルとそろえてください。ルートと処理の対応が崩れた場合や、未対応の処理をハンドラーに加えた場合はエラーになります。
- Go からは `ToRails(mainGo)` でファイル名と内容のマップを、`FromRails(routes, controller)` で `main.go` の内容を取得できます。
- CLI が読むのは上記の3ファイルだけです。ほかのファイルに書いた処理、データベース、ミドルウェア、アプリ固有の設定は移行されません。生成する Go の `main` はルートの登録だけを行います。

### Equivalence で違いを探す

[Equivalence](https://github.com/s4na/equivalence/blob/main/docs/compare.ja.md) の `equiv` を用意して、上の API 変換と同じシェルで実行します。

```sh
compare_api() {
  equiv compare --left "$1" --right "$2" --endpoint 'GET /scale/:n' --endpoint 'GET /step/:n'
}
compare_api testdata/http-go "$out/rails"
compare_api "$out/rails" "$out/restored-go"
compare_api testdata/rails "$out/go"
compare_api "$out/go" "$out/restored-rails"
```

どの組み合わせでも2つのルートに `equivalent` が表示されます。これは静的解析で扱える整数の範囲の判定です。不正な入力への応答は HTTP テストで確かめます。

次に、戻した Go のコピーだけで条件を変えてみます。

```sh
mkdir "$out/changed"
sed 's/n >= 5/n > 5/' "$out/restored-go/main.go" > "$out/changed/main.go"
compare_api "$out/rails" "$out/changed"
```

`/step` で `different` と入力値 `5` が表示され、終了コードは `1` になります。
