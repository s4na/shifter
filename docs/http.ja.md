# Go と Rails の GET API を往復する

[English](http.md) · **日本語** · [ガイド一覧](README.ja.md)

[実行環境](development.ja.md)を用意します。Railties と Action Pack が必要です。
データベースを使う処理は[アプリの変換](applications.ja.md)を参照してください。

## 2 つの API をテストする

```sh
go test -count=1 -v -run '^TestHTTPRoundTrip$' ./cmd/shifter
```

Go では `httptest` でルーターを呼び、Rails では `Rack::MockRequest` で Rails アプリにリクエストを渡します。
サーバーの起動やデータベースは不要です。
両方向とも変換前、変換後、元の言語に戻した後で、11 通りのステータスと本文を確かめます。
成功すると各段階で `11 cases OK` と表示されます。
本文の末尾の改行は比較から除きます。

| リクエストの例 | ステータス | 本文 |
| --- | --- | --- |
| `GET /scale/-3` | 200 | `{"value":-3}` |
| `GET /step/4` | 200 | `{"active":false}` |
| `GET /step/5` | 200 | `{"active":true}` |
| `GET /scale/2147483648` | 400 | `invalid number` |
| `GET /step/5x` | 400 | `invalid number` |

## コードを生成する

API の変換では、入力と新しい出力先をディレクトリで指定します。既存の出力先には書き込みません。

```sh
out=$(mktemp -d)
go run ./cmd/shifter to-rails testdata/http-go "$out/rails"
go run ./cmd/shifter to-go "$out/rails" "$out/restored-go"

go run ./cmd/shifter to-go testdata/rails "$out/go"
go run ./cmd/shifter to-rails "$out/go" "$out/restored-rails"
```

## 対応範囲

[Go の main.go](../testdata/http-go/main.go) と [Rails のルート](../testdata/rails/config/routes.rb)・[コントローラー](../testdata/rails/app/controllers/numbers_controller.rb) が変換対象の書き方です。

- `GET /名前/:n` で符号付き 32 ビットの 10 進整数を受け取ります。計算が符号付き 64 ビットに収まる範囲で使ってください。
- パスの名前、JSON のキー、`n` を使った計算式や比較式を変更できます。
  応答は整数か真偽値を 1 つ含む JSON です。
  パスの名前は英小文字で始め、続きには英小文字、数字、アンダースコアを使います。
- 整数以外のパスの解釈はフレームワークによって異なります。
  例えば `GET /scale/.5` は Rails ではルートに一致せず 404、Go では整数への変換に失敗して 400 になります。
- 入力チェックや登録順はサンプルとそろえてください。ルートと処理の対応が崩れた場合や、未対応の処理をハンドラーに加えた場合はエラーになります。
- Go からは `ToRails(mainGo)` でファイル名と内容のマップを、`FromRails(routes, controller)` で `main.go` の内容を取得できます。
- CLI が読むのは上記の 3 ファイルだけです。
  ほかのファイルに書いた処理、データベース、ミドルウェア、アプリ固有の設定は移行されません。
  生成する Go の `main` はルートの登録だけを行います。

## Equivalence で違いを探す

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

どの組み合わせでも 2 つのルートに `equivalent` が表示され、終了コードは `0` です。
これは静的解析で扱える整数の範囲の判定です。
不正な入力への応答は HTTP テストで確かめます。

次に、戻した Go のコピーだけで条件を変えてみます。

```sh
mkdir "$out/changed"
sed 's/n >= 5/n > 5/' "$out/restored-go/main.go" > "$out/changed/main.go"
compare_api "$out/rails" "$out/changed"
```

`/step` で `different` と入力値 `5` が表示され、終了コードは `1` になります。
