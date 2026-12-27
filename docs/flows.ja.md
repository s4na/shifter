# Go のハンドラーを分岐ごとに移す

[English](flows.md) · **日本語** · [ガイド一覧](README.ja.md)

[Rails の編集用プロジェクト](projects.ja.md)では、Go の条件分岐、途中の `return`、
[固定の応答](responses.ja.md)の順序を引き継げます。
足りない処理は、フックと呼ぶ Ruby の関数で補います。
ルートはハンドラーを接続するまで **501** を返します。
部分的に移したハンドラーは、処理全体を変換できた経路の件数に含めません。

## 条件つきのリクエストを試す

[開発環境](development.ja.md)を用意し、リポジトリのルートで実行します。
この例ではテスト用のヘッダーでプレビューを選びます。
実際の経路を移すときは、元のアプリの認証と認可を引き継いでください。

```sh
out=$(mktemp -d)
mkdir "$out/src"
cat > "$out/src/web.go" <<'GO'
package web
import "net/http"
func preview(next http.HandlerFunc) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        if r.Header.Get("X-Preview") != "yes" { w.WriteHeader(403); return }
        next(w, r)
    }
}
func show(w http.ResponseWriter, r *http.Request) {
    ok := r.Header.Get("Accept") == "text/plain"
    if !ok { http.Error(w, "Need plain text", 406); return }
    w.Write([]byte("Sample"))
}
func install(m *http.ServeMux) {
    m.HandleFunc("GET /sample", preview(show))
}
GO
go run ./cmd/shifter project --partial to-rails "$out/src" "$out/api"
ruby - "$out/api" <<'RUBY'
require File.expand_path("parts.rb", ARGV.fetch(0))
binding = ["GET", "/sample", "preview(show)"]
hooks = {
  "web.go:15:33" => lambda do |env, state, inner|
    next [403, {}, []] unless env["HTTP_X_PREVIEW"] == "yes"
    inner.call
  end,
  "web.go:10:5" => ->(env, state) { {"ok" => env["HTTP_ACCEPT"] == "text/plain"} }
}
env = {"REQUEST_METHOD" => "GET"}
app = ShiftedFlows.bind(binding, hooks)
p [ShiftedFlows.bind(binding).call(env).first, app.call(env).first,
   app.call(env.merge("HTTP_X_PREVIEW" => "yes")).first,
   app.call(env.merge("HTTP_X_PREVIEW" => "yes", "HTTP_ACCEPT" => "text/plain")).first]
RUBY
```

ルートは 1 件、処理全体の変換は 0 件で、最後に `[501, 403, 406, 200]` と表示されます。
最初はフックが不足し、次はプレビューの条件を満たさないため、処理が止まります。
プレビューを有効にすると、生成した分岐が 2 種類の応答から 1 つを選びます。

## レポートを読んで接続する

`shifter-project.json` の `parts.flows.report.flows` を確認します。
レポートと生成コードには元のコードの位置、名前、値が含まれるので公開しないでください。

1. `binding` のメソッド、パスのパターン、呼び出し先が一致する項目を選び、
   `source` にあるハンドラーを読みます。各フックの範囲は `key` から `end` の直前までです。
   ファイル名、行、バイト単位の列で示します。複数の文や `if` の初期化文が含まれることもあります。
2. `steps` を読み、各キーに対応するフックを**すべて**用意します。
   編集するとキーが変わったり別の処理を指したりするため、再確認してください。
   登録やフック、応答のキーはリクエストから受け取らないでください。
3. アクセスを拒否した場合と許可した場合の応答と保存結果を、隔離した環境で比べます。
   `config/handlers.rb` で `require_relative "../parts"` を読み込み、登録とフックを定義します。
   既存の項目を残したまま、`HANDLERS` を凍結する前に
   `binding => ShiftedFlows.bind(binding, hooks)` を追加します。

フックには Rack の環境と、リクエストごとに新しく作って共有するハッシュが渡ります。
副作用、エラー時の処理、トランザクションの範囲を確認してください。

| フック | 実装する処理 |
| --- | --- |
| `around` | 元のラッパーを移します。第 3 引数は後続の処理です。アクセスを確認した場合だけ `inner.call` を呼び、Rack の応答を返します。 |
| `run` | 各文を順番に実行し、必要な結果を共有ハッシュに入れます。戻り値は使いません。 |
| `nil`、`bool`、`text` | 代入までの処理を実行し、レポートの `result` の文字列をキーとして比較する値をハッシュで返します。Go で nil と等しい場合に限り、nil の比較用に Ruby の `nil` を渡します。 |
| `input` | 次の呼び出しの前に [パスの値](path-inputs.ja.md)を 1 つ読み取ります。`result` をキーにして nil 以外の値をハッシュで返し、リクエストの状態にも入力を保存します。 |
| `predicate` | 条件全体を評価し、`true` か `false` を返します。 |
| `finish` | その経路の処理を終え、ステータス、ヘッダー、本文を返します。値を返さない `return` でも必要になる場合があります。 |

フックが 1 つでも欠けていると、どのフックも実行せず 501 を返します。
比較用のキーがない場合や判定が真偽値にならない場合は、その時点で処理を止め、501 を返します。
それまでの副作用は取り消されません。フックの例外は呼び出し元に伝わります。

## 経路ごとの条件を指定してラッパーを共有する

複数の経路を同じラッパーで包む場合も、経路ごとに条件を指定します。
開発用のツールで [Go と Rack の合成例](../internal/flows/guard_test.go)を試します。

```sh
go test -count=1 -run '^TestWrapperPoliciesAreBoundPerRoute$' ./internal/flows
```

テストが通ります。GET と POST では必要な権限を変え、DELETE には別のラッパーを使います。
拒否を含む 9 通りでステータスを照合し、指定のない経路にほかの経路の許可が適用されないことも確認します。
ヘッダーで権限を指定するのはこの試験用です。

1. `around` フックのうち `guard` があるものを探し、ラッパーの処理と呼び出し元を確認します。
   関数には `guard` の `[declaration]` を、メソッドには `[declaration, receiver]` をキーとして使います。
   メソッドではラッパーとハンドラーを同じ変数から呼ぶ場合が対象です。
   `receiver` が示すのは変数の宣言位置です。実際のオブジェクト、保持する状態、登録時の処理は別途確認します。
2. `wrappers` ハッシュで、確認したキーに `{call: implementation, policies: rules}` を対応付けます。
   `rules` では各経路の正確な `binding` に nil 以外の変更できない値で条件を指定します。
   `implementation` は固定の登録情報、条件、Rack の環境、リクエストごとの状態、`inner` の順に受け取ります。
   リクエストごとに認証と認可を行い、許可した場合だけ `inner.call` を呼びます。
   拒否する場合も含め、Rack の応答を返してください。
3. `ShiftedFlows.bind(binding, hooks, responders, wrappers)` を呼びます。使わない引数には空のハッシュを渡します。
   実装や条件が欠けていれば、どのフックも実行せず 501 を返します。
   個別の `around` に指定があればそちらが優先され、不正な指定でも共通の実装には切り替わりません。

`guard` がない場合や呼び出し元ごとに起動時の処理が異なる場合は、個別の `around` を使います。

## 判定と早期終了を 1 つのフックにまとめる

`if !check(w, input) { return }` では、判定と拒否時の応答を 1 つのフックで実装できます。
リポジトリのルートで[合成例](../internal/flows/check_test.go)を実行します。

```sh
go test -count=1 -run '^TestEarlyReturnMatchesAuthorizedAndDeniedRequests$' ./internal/flows
```

テストが通ります。GET、HEAD、POST、PATCH の計 24 件で Go と Rack のステータス、ヘッダー、本文を比べ、呼び出し順も確認します。
ヘッダーはログイン状態やリクエストの条件を変えて試すためのものです。
2 つの判定を通過すると、生成したコードがリダイレクト、ステータスだけの応答、文字列の応答を選びます。
この応答を返すフックは不要です。

1. `predicate` フックのうち `check` があるものを探し、`check.declaration` が示す関数かメソッドを読みます。
   判定、ヘッダー、副作用をすべて移してください。外側のラッパーとほかのフックも引き続き必要です。
2. 元のリクエストを渡す場合は、`hooks` の判定のキーに
   `ShiftedFlows.check(binding, key) { |route, env, state| ... }` を指定します。
   ブロックは対象経路の登録情報を受け取ります。`check.parameter` がハンドラーの第 3 引数を指す場合は、
   ラッパーが確認した値をリクエストの状態に保存します。たとえば `state[:actor]` に保存し、
   呼び出しに `argument: :actor` を加えると、ブロックの第 4 引数にその値が渡ります。
   この形式は、引数の最初の参照で、同じ名前付き型のまま直接渡す場合が対象です。
3. 続行する場合だけ `true` を返します。終了する場合は 300〜599 のステータス、
   ヘッダーのハッシュ、`each` を使える本文を Rack の応答として返します。
   必要な値がない場合、nil の場合、判定が不正な場合には 501 で停止します。
   対になる `check.finish` は自動で接続されます。別途このフックを指定した場合や
   別の経路の判定を流用した場合は、どのフックも実行せずに止まります。

ほかの形式で応答する場合は、元の 2 つのフックを個別に実装します。
判定で拒否時だけ書き込む場合、その後の[固定応答](responses.ja.md#移せる範囲)を移せます。
ほかにも書き込みがあると手動での応答が必要になるため、続行と終了の両方でレスポンスライターの使い方を確認してください。

## 表示処理を共有し、呼び出しごとの引数を引き継ぐ

`finish` フックに `render` がある場合は、表示用の関数を一度だけ実装して共有できます。
Shifter は元の名前とステータスをその関数に渡します。テンプレートの読み込みや処理の推測は行いません。
リポジトリのルートで[合成例](../internal/flows/render_test.go)を試します。

```sh
go test -count=1 -run '^TestRenderKeepsTheBindingDeclarationAndCallSite$' ./internal/flows
```

テストが通ります。拒否を含む GET、HEAD、POST の 9 件で、ステータス、関数が設定するヘッダー、本文を比べます。

1. 呼び出し全体と `render.declaration` が示す関数を確認します。フック内の処理が 1 回の呼び出しだけで、
   その直後に値を返さない `return` があるか、そこで終了する場合が対象です。
   引数は元のレスポンスライター、元のリクエスト、空でない文字列定数、200〜599 の整数定数、
   名前付きの構造体の順です。最後の引数は変数か構造体のリテラルに限ります。
   メソッドではハンドラーと同じレシーバーを使います。実行時の状態は呼び出し元ごとに確認してください。
2. `renderers` ハッシュのキーに確認した宣言位置を指定し、表示処理を実装した関数を登録します。
   関数は固定の登録情報、Rack の環境、リクエストの状態、名前、ステータス、表示用の値の順に受け取ります。
   元の関数の判定、ヘッダー、描画とその他の副作用を移し、Rack の応答を返します。
   名前はデータとして扱い、テンプレートは事前に確認した一覧から選んでください。
3. フックのキーに `ShiftedFlows.render(binding, key, renderers) { |route, env, state| ... }` を指定します。
   ブロックで最後の引数を用意します。`render.data` から `render.data_end` の直前までの処理を、
   構造体のリテラル内の呼び出しも含めて確認します。外側のラッパーやほかのフックも必要です。

選ばれた分岐だけが表示用の値を用意します。値が nil なら表示処理を呼ぶ前に 501 で止まります。
実装やブロックがない場合や、別の呼び出し箇所や経路のフックを使い回した場合は、
どのフックも実行せず 501 を返します。従来どおり `finish` 全体を個別に実装することもできます。

## エラー応答を共有する

一部の `finish` フックには `responder` という位置情報があります。
これは同じ Go パッケージ内の関数か、ハンドラーと同じレシーバーのメソッドの宣言位置です。
エラーが nil でない分岐で、元のレスポンスライターと直前に判定したエラーを渡してすぐに戻る場合が対象です。
呼び出す関数の本体は手で移します。

呼び出し元をすべて確認したら、その関数を一度だけ実装して共有できます。
`responder` の宣言位置をキーにしたハッシュを `ShiftedFlows.bind` の第 3 引数に渡します。
関数はリクエストの環境、状態、判定した値を受け取り、Rack の 3 要素を返します。
アクセス制御、ログ、ヘッダー、その他の副作用も移してください。直前のフックには実際のエラーを返させます。
この例で応答に含めるのは決まった入力エラーのメッセージだけです。内部のエラーの詳細は利用者に返さないでください。

```sh
out=$(mktemp -d)
mkdir "$out/src"
cat > "$out/src/web.go" <<'GO'
package web
import (
    "errors"
    "net/http"
)
func check(value string) error {
    if value == "" { return errors.New("required") }
    return nil
}
func reject(w http.ResponseWriter, problem error) {
    http.Error(w, problem.Error(), 400)
}
func show(w http.ResponseWriter, r *http.Request) {
    if err := check(r.Header.Get("X-A")); err != nil { reject(w, err); return }
    if err := check(r.Header.Get("X-B")); err != nil { reject(w, err); return }
    w.WriteHeader(204)
}
func register(m *http.ServeMux) {
    m.HandleFunc("GET /check", show)
}
GO
go run ./cmd/shifter project --partial to-rails "$out/src" "$out/api"
ruby - "$out/api" <<'RUBY'
require File.expand_path("parts.rb", ARGV.fetch(0))
binding = ["GET", "/check", "show"]
check = ->(value) { {"err" => value.to_s.empty? ? ArgumentError.new("required") : nil} }
hooks = {
  "web.go:14:8" => ->(env, state) { check.call(env["HTTP_X_A"]) },
  "web.go:15:8" => ->(env, state) { check.call(env["HTTP_X_B"]) }
}
responders = {
  "web.go:10:1" => lambda do |env, state, error|
    headers = {"content-type" => "text/plain; charset=utf-8", "x-content-type-options" => "nosniff"}
    [400, headers, [error.message + "\n"]]
  end
}
app = ShiftedFlows.bind(binding, hooks, responders)
env = {"REQUEST_METHOD" => "GET"}
p [ShiftedFlows.bind(binding, hooks).call(env).first,
   app.call(env).first, app.call(env.merge("HTTP_X_A" => "a")).first,
   app.call(env.merge("HTTP_X_A" => "a", "HTTP_X_B" => "b")).first]
RUBY
```

結果は `[501, 400, 400, 204]` です。共通のエラー応答が未設定の場合、どちらの入力チェックも始めずに止まります。
接続後は、どちらのチェックで失敗しても 400 を返します。両方のヘッダーを渡すと固定の 204 応答まで進みます。

個別の `finish` があれば、値が不正でもそちらを優先します。必要な処理はすべて呼び出せる状態にしてください。
外側のラッパーやほかのフックの接続も引き続き必要です。
別のレシーバーを使う場合や、引数の加工や追加処理を含む分岐には、個別のフックを用意します。

## range の反復順を保つ

リポジトリのルートで[入れ子のループのテスト](../internal/flows/iteration_test.go)を実行します。

```sh
go test -count=1 -run '^TestNestedRangesReturnFromHandler$' ./internal/flows
```

テストが通ります。空の入力、値の重複、内側からの早期終了を含む GET と POST の計 10 件で、
Go と Rack のステータスと本文を比較します。

`range` ステップの `range.index` と `range.value` はループ変数名です。
キーと値の組ごとに `then` の処理を実行します。`return` は外側のループも含めてハンドラーを終了します。
フックを接続するときは次の点を確認してください。

- `[]string` のリテラルに UTF-8 の定数だけが添字なしで並んでいれば、
  `range.strings` に値が入り、キーと値の組が自動で作られます。
- それ以外の `range` フックは `[キー, 値]` の配列を反復順に返します。
  行の配列には `ShiftedFlows.indexed(rows)` を使えます。
  キーだけを宣言した場合は値に nil を渡します。形式が不正なら、反復前に 501 で止まります。
- ループ内のフックから `ShiftedFlows.item(state, key)` を呼ぶと、ステップの `key` に対応する
  現在の組を取得できます。外側の組を読むには外側のキーを使います。ループを抜けるとその組は残りません。

変数は `:=` で宣言してください。再代入、変数のアドレスの取得、`break`、`continue` は対象外です。
有限の入力だけを用意し、実際の型や反復順、副作用、反復元の変更を確認してください。
マップの順序は決まっていません。型を推定できない場合もあるので、チャネルやイテレーター関数は使わないでください。

## 行のキーを記録して行を絞り込む

`for _, p := range paints { seen[p.Code] = true }` のようなループでは、
行ごとにキーを真偽値のマップに記録できます。
ループの本体が `if seen[p.Code] { out = append(out, p) }` だけの場合や、
条件が `!seen[p.Code]` の場合は、該当する行を別のスライスに追加します。
[4 件のリクエストを比べるテスト](../internal/flows/rows_test.go)を実行します。

```sh
go test -count=1 -run '^TestRowMembershipMatchesGo$' ./internal/flows
```

テストが通ります。GET と POST でアクセスを許可した場合と拒否した場合を比較します。
キーの重複、マップに false が入った項目、出力先に元からある行も確認します。

`rows` フックはループ 1 つ分のデータを返します。行を追加する例では、
`{"paints" => rows, "seen" => flags, "out" => selected}` のようなハッシュを返します。
`rows.source`、`rows.members`、指定があれば `rows.output` の変数名を使います。
次のデータをリクエストごとに用意してください。

- 元の行は項目名を文字列にしたハッシュの配列です。順序を保ちます。
  各キーを `rows.field` と `rows.key_type` で確認します。対応する型は UTF-8 の文字列と
  符号付き 64 ビット整数（64 ビット環境の Go の `int` または `int64`）です。
- マップにはキーを真偽値に対応付けたハッシュを使います。キーがなければ false とみなします。
  出力先がないループでは、各行のキーに true を設定します。
- 絞り込んだ行の出力には変更できる別の配列を使います。
  true の行が重複も含めて順番に追加されます。`rows.exclude` が true なら、
  値が false の行とキーがない行だけを追加します。同じ行を再利用するので行は変更しないでください。
  キーが不正なら、このループで変更する前に 501 で止まります。それ以前の変更は残ります。

各データの取得元を確認し、前後のフックで認可を引き継いでください。
行の絞り込みだけでは、どの利用者にデータを見せてよいかは判定できません。

## ハンドラーの終了時に後片付けをする

リポジトリのルートで[後片付けのテスト](../internal/flows/cleanup_test.go)を実行します。

```sh
go test -count=1 -run '^TestCleanupRunsAtHandlerExit$' ./internal/flows
```

テストが通ります。ループ内からの早期終了を含む POST と DELETE のステータスと呼び出し順を比較します。
Ruby で例外が発生した場合も後片付けを実行することを確認します。

`defer resource.Close()` と `defer release(resource)` の `resource` には、
ハンドラー内で宣言した変数を使います。後者には同じパッケージの関数が必要です。
`defer` フックではその時点の値を保持し、引数なしで呼び出せる処理を返してください。
例えば `->(_env, state) { file = state.fetch(:file); -> { file.close } }` です。
実際の処理を読み、応答の書き込みやパニックからの復帰を行わない後片付けだけに使ってください。

生成したハンドラーは、その文に到達したときにフックを呼びます。
フックから受け取った処理は、ハンドラーが終了してラッパーに戻る直前に登録の逆順で実行します。
後片付けの戻り値は使いません。フックが呼び出せない値を返すと、ハンドラーは 501 で止まり、
それまでに登録した処理を実行します。例外は後片付けの後に伝わります。
後片付けで例外が発生した場合は最後の例外が伝わります。

## 取得した資源だけを返す

リポジトリのルートで[中断時のテスト](../internal/flows/acquire_test.go)を実行します。

```sh
go test ./internal/flows -run '^TestSelectRegistersOnlyAnAcquiredResource$' -count=1
```

テストが通ります。POST と DELETE の計 4 件でステータスと後片付けの順序を比較します。
各リクエストで実行可能な分岐は 1 つです。Rack では後続のフックが例外を出した場合も資源を返すことを確認します。

Go の `select` で分岐が次の 2 つだけなら、どちらが先でも対応します。
一方は `chan struct{}` の変数に `struct{}{}` を送り、同じチャネルから受信する関数を
`defer` で登録します。もう一方は `<-r.Context().Done()` を待ち、そのまま戻ります。
チャネルとリクエストが途中で変わらないことを確認してください。

1. `acquire` フックに分岐全体の処理を実装します。同期、中断の検知、両方を選べる場合の判断は
   移植先で実装してください。Rack はリクエストの内容から中断を推測しません。
2. 取得に成功したら、資源を解放する関数を返します。ハンドラーは後続の処理に進みます。
   終了時にその関数を、他の `defer` と合わせて登録の逆順で 1 回だけ実行します。
   フックから戻る前に例外が発生した場合は、フック内で必要な後片付けをしてください。
3. 中断したら `:cancelled` を返します。値を返さない `return` に対応する別の `finish` フックで
   応答を用意します。後続の処理を飛ばし、資源を解放する関数も登録しません。
   `acquire` が `:cancelled` 以外で呼び出せない値を返すと、501 で止まります。

## 関数の戻り値やクエリの値を比較する

リポジトリのルートで[クエリのテスト](../internal/flows/string_test.go)を実行します。

```sh
go test ./internal/flows -run '^TestDirectStringAndQueryGuards$' -count=1
```

テストが通ります。GET 22 件で Go と Rack のステータスを比較し、
早期に拒否した場合はクエリを読まないことも確認します。

定数の文字列と直接比較するときは、計画に示されたフックを使ってください。
生成した処理が `!=` を含む比較を行います。

- `string` は文字列を返す同じパッケージの関数やメソッドに使います。
  副作用を含めて呼び出しを移し、結果の文字列を返してください。
- `query` は `r.URL.Query().Get("mode")` のように空でない固定のキーを読みます。
  この時点の**デコード前**のクエリ文字列を返してください。
  先に変更されていなければ `->(env, _) { env.fetch("QUERY_STRING") }` を使えます。
  生成した処理はパーセント表記とプラス記号をデコードし、不正な表記やエスケープされていない
  セミコロンを含む組を除きます。最初に一致した値を比較し、キーがなければ空文字を使います。
  Go 1.26 と 1.27 の既定の設定では、空の項目も含めて 10,000 件を超えるクエリも空文字になります。
  `GODEBUG=urlmaxqueryparams` による設定の変更は対象外です。

これらの呼び出しでは、以前の `predicate` が上記のフックに変わります。
真偽値など文字列以外を返すと 501 になります。再生成した後は接続先を見直してください。

## 局所関数を呼び出し、数字を読み進める

リポジトリのルートで[局所関数のテスト](../internal/flows/local_test.go)を実行します。

```sh
go test ./internal/flows -run '^TestLocalCallsAndDigitScan$' -count=1
```

テストが通ります。7 件のリクエストで呼び出し順、ステータス、本文を比較します。
本文にはマルチバイト文字の後の位置がバイト単位で入ります。

- 局所関数 `func(string) (string, bool)` の `lookup` フックでは、呼び出せるオブジェクトを返します。
  関数の本体、参照する変数、副作用を移してください。`lookup_value` ステップはレポートの
  文字列定数 `lookup.argument` を渡して呼び出し、`[文字列, true]` または `[文字列, false]` を受け取ります。
  宣言も各呼び出しもハンドラー直下に置く形が対象です。各呼び出しの結果は `:=` で
  2 つの新しい変数か、1 つの新しい変数と `_` に代入します。
  応答の書き込み先やリクエストを直接参照する関数や、入れ子の関数、ループ、
  チャネルの送受信を含む関数は対象外です。
- 同じ階層にある `for i < len(s) && s[i] >= '0' && s[i] <= '9' { i++ }` では、
  `digits` フックが `[文字列, 開始位置]` を返します。Go の文字列やバイト列のバイトをそのまま渡します。
  開始位置は 0 以上、バイト数以下の Go の `int` です。Rack が ASCII の数字だけを読み進めます。
- 後続のフックでは `lookup_value` または `digits` ステップのキーを使い、
  `ShiftedFlows.value(state, key)` で呼び出し時の結果の組か走査後のバイト位置を読みます。
  結果はハンドラーの終了時まで残ります。その後の再代入は自分で処理してください。
  フックが不正な値を返すと 501 で止まります。

## 値とエラーをラッパーに返す

```sh
go test ./internal/flows -run '^TestWrappedResults$' -count=1
```

同じハンドラーに異なる真偽値を渡す 2 つの登録を使い、Go と Rack で 12 件を比べます。
途中で処理を終える場合も含め、応答とカーソルを閉じる順番を確認します。

- 同じパッケージのラッパーがハンドラーと真偽値の定数を受け取り、`http.HandlerFunc`
  を返す形を扱えます。ハンドラーは書き込み先、リクエスト、追加の引数を 1 つ受け取り、
  `(any, error)` を返します。`result_option` がある計画では、`around` に
  `(env, state, inner, option)` を受け取る関数を渡します。利用条件を判定し、追加の
  入力を共有状態に置き、`inner.call` の結果を Rack の応答に変えてください。
  別の関数を呼んで結果をそのまま返す場合も、登録時の真偽値を引き継ぎます。
  利用条件は推測しません。
- `result` では、戻り値を返す部分を含めた指定範囲を実装し、
  `ShiftedFlows::Result.new(value, error)` を返します。直前に nil と比較した
  エラーをそのまま返す場合は、追加のフックを省けます。同じパッケージのエラー型に
  定数を順に渡している場合は、型名 `type` と各値 `fields` を
  `ShiftedFlows::Failure` で渡せます。対象は文字列、真偽値、符号付き 32 ビットに
  収まる `int` の最大 8 項目です。エラーの意味はラッパーで実装してください。
- `Query` か `QueryContext` の結果を局所変数に受け取ると、`Next()` の判定ごとに
  `cursor` を呼べます。真で本体を実行し、偽でループを抜けます。検索、行の読み取り、
  カウンターの更新、後片付け、エラーの確認は指定位置で実装します。`result` や
  `cursor` が不正な値を返すと 501 で止まります。DB 接続はここでは生成しません。

## 対応範囲

通常の Go のルート登録で、同じパッケージのハンドラーと、同じパッケージの関数で 1 回包んだハンドラーが対象です。
`if`、`else if`、`else`、`return` を引き継ぎます。
リクエストメソッドは文字列や `http.MethodGet` などの Go の標準定数と比較できます。
直前に代入した変数は nil、真偽値、文字列と比較できます。
複雑な条件には `predicate` フックが必要です。
値とエラーを受け取るラッパーか、対応するループや `select` がある場合に生成します。分岐がある場合は、対応する比較、局所関数の呼び出し、
早期終了の判定、表示関数の呼び出し、固定の応答のいずれかを含む場合も生成します。

その他のループと `defer`、`switch`、`select`、ゴルーチン、入れ子の関数、24 階層を超える分岐は対象外です。
読み飛ばした項目は `parts.flows.report.issues` で確認し、その経路の処理全体を自分で用意してください。
単独のコマンドや逆方向の変換はありません。
