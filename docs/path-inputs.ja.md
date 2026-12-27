# Go のパスの値を Rails で読み取る

[English](path-inputs.md) · **日本語** · [ガイド](README.ja.md)

[プロジェクト](projects.ja.md)の生成時に、`r.PathValue("slot")` による読み取りと一部の整数変換を Ruby の関数に移せます。
[Go の分岐](flows.ja.md)を確認し、元のアクセス制御を通過してから関数を呼び出します。
読み取った値とエラーを保存し、同じリクエストのほかのフックからも使えます。

## 数値と 2 種類のエラーを試す

リポジトリのルートで[開発用のツール](development.ja.md)を使います。
この例では、Rails から Rack に渡るパスの値を用意します。

```sh
out=$(mktemp -d)
mkdir "$out/src"
cat > "$out/src/web.go" <<'GO'
package web
import (
    "fmt"
    "net/http"
    "strconv"
)
func show(w http.ResponseWriter, r *http.Request) {
    id, err := strconv.ParseInt(r.PathValue("slot"), 10, 64)
    if err != nil { http.Error(w, "Invalid", 400); return }
    fmt.Fprint(w, id)
}
func register(m *http.ServeMux) {
    m.HandleFunc("GET /goods/{slot}", show)
}
GO
go run ./cmd/shifter project --partial to-rails "$out/src" "$out/api"
ruby - "$out/api" <<'RUBY'
require File.expand_path("parts.rb", ARGV.fetch(0))
binding = ["GET", "/goods/:slot", "show"]
key = "web.go:8:16"
hooks = {
  "web.go:8:5" => ShiftedPaths.hook(binding, key),
  "web.go:10:5" => lambda do |env, state|
    id = state.fetch(key).fetch("value")
    [200, {"content-type" => "text/plain; charset=utf-8"}, [id.to_s]]
  end
}
app = ShiftedFlows.bind(binding, hooks)
["007", "7x", "9223372036854775808"].each do |text|
  env = {"REQUEST_METHOD" => "GET", "action_dispatch.request.path_parameters" => {slot: text}}
  status, headers, body = app.call(env)
  p [status, body.join]
end
RUBY
```

処理全体を変換できた経路は 0 件です。この試験のためにフックを接続しています。
Ruby は `[200, "7"]` のあとに `[400, "Invalid\n"]` を 2 回表示します。
入力の末尾に英字がある場合と、符号付き整数の上限を超えた場合です。

## 読み取り関数を確認して呼び出す

`shifter-project.json` は非公開で保管します。`parts.path_inputs.report` の `inputs` と `issues` を調べます。
入力ごとに対象ルートの `binding` と、前後の処理を含む `hook` が記録されます。
`key` から `end` の直前までが入力の式です。元のコードと、`helper` があればその宣言を確認してください。
リクエストからルートやキーを受け取らないでください。

- `ready` が真なら、`ShiftedPaths.hook(binding, key)` で代入だけを行うフックを実装できます。
  値を比較するフックと `input` フックで、元の変数名に対応する値を返します。
  ルートやキーが不明な場合、代入以外の処理がある場合、必要なブロックがない場合はフックを返しません。
  パスの値が取得できなければ、応答は 501 になります。
- それ以外の式は、前後の処理を含めてフックを実装します。
  `read = ShiftedPaths.reader(binding, key)` で関数を取得できたことを確認してから接続します。
  先に行う処理や条件判定の順序を保ち、元の式を評価する位置で `read.call(env, state)` を呼びます。
  入力がない場合や不正な場合には `ShiftedPaths::MissingInput` が発生します。
  その入力を使う処理に進む前に止めてください。
- どちらも `state[key]` にハッシュを保存します。元の処理に沿って `"error"` を確認します。
  検査後、後続のフックで `state.fetch(key).fetch("value")` を SQL の引数に使えます。
  直接の呼び出しでは[引数の配列を組み立てる](sql-links.ja.md#パスの値から-sql-の引数を組み立てる)こともできます。
  対象の操作と引数の順序を確認してください。読み取り関数は SQL を実行しません。

## 呼び出しの前に入力を読み取る

パスの値を新しい変数に入れ、次の代入でその変数を直接引数に渡し、結果を nil と比較する場合、
入力の読み取りを呼び出しから分けられます。
レポートで `input` と `nil` が続く箇所を探します。
次の代入が `if` の冒頭にある場合も、それぞれのキーにフックを接続します。
再生成する場合は、以前両方の処理を担当していたフックを使う前に対象の範囲を確認します。

どちらかのフックがなければ、実行前に 501 を返します。
元のコードが整数変換のエラーを捨てている場合、生成した `input` フックは変換に失敗すると 501 で処理を止めます。
ゼロや上限、下限の値を使って後続の検索を実行しないためです。
別の動作を再現する場合は、エラー時の処理を確認し、独自のフックで読み取り関数を使ってください。
元の Go に変換エラーを判定する分岐があれば、その分岐に従います。

## 元の入力に合わせる

`sources` の順に値を調べます。`capture` では Rails のパスのパラメーターからシンボルのキーで値を読みます。
`form` はその時点の `r.Form.Get` が返す最初の値、`path` はルートのパターンに含まれない Go のパスの値です。
後者の 2 種類があるときは `reader` または `hook` に `|kind, name, env, state|` を受け取るブロックを渡します。
元の取得処理を移し、Go で値が見つからない場合は空文字列を返します。Rails がまとめたパラメーターは使わないでください。
`"0"` や数値として不正な文字列でも、空でない値が見つかれば次の入力を調べません。

整数変換は `strconv.ParseInt(text, 10, 64)` に対応します。先頭の符号は任意で、ASCII の数字を使います。
書式が不正ならゼロと `ShiftedPaths::InvalidInteger`、範囲外なら上限または下限と `ShiftedPaths::IntegerOverflow` を返します。
Go の補助関数がエラーを捨てていても、処理を確認できるように読み取り関数はエラーを記録します。

通常のルート登録にある名前付きのパス要素が対象です。
同じパッケージの補助関数がパスの値を 1 つ読み取って整数に変換する場合と、空文字列なら別の値を試してから変換する場合にも対応します。
ミドルウェアや別の変数を介したリクエストの変更をすべて検出することはできません。
デコード、経路の選択、フォームの解析は隔離した環境で確認します。認可やデータベースへのアクセスなど、ほかの処理は明示的にフックに残します。
