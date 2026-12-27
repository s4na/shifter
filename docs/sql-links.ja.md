# Go のハンドラーから SQL 操作をたどる

[English](sql-links.md) · **日本語** · [ガイド](README.ja.md)

[Go の分岐を移す](flows.ja.md)とき、フック内でどのデータベース操作が必要かを調べられます。
[プロジェクト](projects.ja.md)の生成時に `--sql-root` を指定すると、ハンドラーと[検索](queries.ja.md)や[書き込み](mutations.ja.md)を照合します。
一部の読み取りには Ruby の補助関数も生成します。どこで使うかは自分で指定します。
調査時にルートを接続したり、データベースを開いたりすることはありません。

## アクセスを確認してから読み取る

リポジトリのルートで[開発用のツール](development.ja.md)を使い、一時的な SQLite データベースで試します。
ここではテスト用のヘッダーでプレビューを許可します。実際のハンドラーを接続する前に、本来のアクセス制御を移してください。

```sh
out=$(mktemp -d)
mkdir "$out/web" "$out/inventory"
echo "module example.invalid/desk" > "$out/go.mod"
cat > "$out/inventory/db.go" <<'GO'
package inventory
import (
    "context"
    "database/sql"
)
type Store struct{ db *sql.DB }
func (s *Store) Label(ctx context.Context, area, id int64) (string, error) {
    var title string
    err := s.db.QueryRowContext(ctx, "SELECT title FROM samples WHERE id = ? AND area = ?", id, area).Scan(&title)
    return title, err
}
GO
cat > "$out/web/web.go" <<'GO'
package web
import (
    "fmt"
    "net/http"
    "strconv"
    "example.invalid/desk/inventory"
)
type server struct{ db *inventory.Store }
func preview(next func(http.ResponseWriter, *http.Request, int64)) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        if r.Header.Get("X-Preview") != "yes" { w.WriteHeader(403); return }
        next(w, r, 4)
    }
}
func (s server) show(w http.ResponseWriter, r *http.Request, area int64) {
    id, err := strconv.ParseInt(r.PathValue("slot"), 10, 64)
    if err != nil { http.Error(w, "Invalid", 400); return }
    title, err := s.db.Label(r.Context(), area, id)
    if err != nil { http.NotFound(w, r); return }
    fmt.Fprint(w, title)
}
func (s server) install(m *http.ServeMux) {
    m.HandleFunc("GET /sample/{slot}", preview(s.show))
}
GO
go run ./cmd/shifter project --partial --sql-root "$out/inventory" to-rails "$out/web" "$out/api"
ruby - "$out/api" <<'RUBY'
require File.expand_path("parts.rb", ARGV.fetch(0))
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
db = ActiveRecord::Base.connection
db.execute("CREATE TABLE samples(id INTEGER PRIMARY KEY, area INTEGER, title TEXT)")
binding = ["GET", "/sample/:slot", "preview(s.show)"]
key = "web.go:18:5"
supply = {2 => ->(env, state) { state.fetch(:area) }}
hooks = {
  "web.go:23:40" => lambda do |env, state, inner|
    next [403, {}, []] unless env["HTTP_X_PREVIEW"] == "yes"
    state[:area] = 4
    inner.call
  end,
  "web.go:16:5" => ShiftedPaths.hook(binding, "web.go:16:16"),
  key => ShiftedArguments.read(binding, "web.go:18:19", "db.go:9:12", provide: supply) do |env, state, lookup|
    lookup.call
  end,
  "web.go:20:5" => lambda do |env, state|
    [200, {"content-type" => "text/plain; charset=utf-8"}, [state.fetch(key).fetch("title")]]
  end
}
env = {"REQUEST_METHOD" => "GET", "HTTP_X_PREVIEW" => "yes",
       "action_dispatch.request.path_parameters" => {slot: "7"}}
app = ShiftedFlows.bind(binding, hooks)
p [ShiftedFlows.bind(binding).call(env).first,
   app.call(env.except("HTTP_X_PREVIEW")).first, app.call(env).first]
db.execute("INSERT INTO samples VALUES(7, 4, 'Sky')")
p app.call(env).values_at(0, 2)
RUBY
```

処理全体を変換できた経路は 0 件です。Ruby の出力の 1 行目は `[501, 403, 404]` です。
順に、フック未設定、アクセス拒否、該当する行がない場合です。
行を追加したあとの 2 行目は `[200, ["Sky"]]` です。

## 呼び出しを確認する

`shifter-project.json` は非公開で保管してください。
Go の分岐の変換結果と別の SQL パッケージがあるときは、`parts.sql_links.report` を確認します。

- `links` にはルート、フック、部品の `layer` と `name` の組み合わせがあります。
  `calls` はハンドラーから直接、または同じパッケージの補助関数を 1 つ経由して SQL パッケージを呼ぶ箇所を示します。
  呼び出し位置、定義の位置、確認できた代入先を記録します。
  最後の定義の位置と `statement` は SQL パッケージ内、それ以外の位置は HTTP パッケージ内です。
- `inputs` は SQL に値を渡す順です。`parameter` は SQL 関数の引数の位置です。コンテキストも含めて 1 から数えます。
  `scope` と `from` を一緒に確認します。パスはソース内の参照先を示します。実行時の値はわかりません。
  計算結果や追跡できない値は `?` になることがあります。
- `reads` は値を 1 つ読む処理、`records` は構造体に読み込む処理の一覧です。
  `converted` は両方の合計です。1 つのルートに複数含まれることがあります。
  `issues` では、さらに深い呼び出しや対応する SQL 文が見つからない箇所などを確認します。
  同じ値への別の参照、遅延処理、認可、更新、トランザクションなども元のコードで確認してください。

照合する 2 つのパッケージは、同じローカルの Go モジュール内に置きます。
`go.mod` の引用符なしのモジュールパスと、実際のディレクトリに一致するインポートが必要です。
依存先の読み込みやビルドタグの解決は行いません。すべての呼び出しを追うことや、実行されるかの判定もできません。
対応が見つからなくても、データベースへの影響がないとは限りません。名前付きのルート表は対象外です。

## 確認した読み取りを接続する

値を 1 つ読む場合は、値とエラーを直接代入し、エラーを nil と比べる箇所が対象です。
呼び出すメソッドはリクエストのコンテキストを受け取り、各入力値を 1 回ずつ `QueryRowContext` に渡し、
値を 1 つ読み取ってエラーと一緒に返す必要があります。入力と結果は `int64` または UTF-8 文字列に限ります。
複数行の検索、書き込み、ほかの処理を含むメソッドは手で移します。

1. ルート、フックの範囲、検索、値を渡す順番、戻り値の名前を確認します。
   キーをリクエストから受け取らず、外側のフックにアクセス制御を移します。
2. `ShiftedReads.hook` に渡すブロックで、データベースの選択、コンテキスト、キャンセル、ラッパーの処理を実装します。
   `custom_receiver` が真なら、Go の独自の型がデータベースを埋め込み、メソッドを上書きしている可能性があります。
   これらの処理を移せるまでは、フックを未設定にしておきます。
3. `lookup.call` に SQL の順で値を渡し、同期的に 1 回だけ実行して結果を返します。
   指定した `ShiftedQueries` の操作が呼ばれ、フックが報告書の変数名をキーにした値とエラーのハッシュを `state[key]` に保存します。
   該当行がない場合、NULL、型の不一致、検索エラーでは、エラーと型のゼロ値を渡します。
   Go のドライバーによる型変換やエラーの種類と異なることがあるため、エラー分岐を確認してください。
   [共通のエラー応答](flows.ja.md#エラー応答を共有する)を使うと、このエラーがそのまま渡ります。
   共有する前にエラーと応答の対応を確認してください。
4. [ルートを接続する](flows.ja.md)前に、アクセス拒否、該当行なし、データベース障害、成功を試します。
   ブロック、検索の呼び出し、データベース接続のいずれかがない場合は 501 を返します。
   不正な引数、複数回の検索、ブロック終了後の検索では例外が発生します。そこまでの処理は元に戻りません。

## パスの値から SQL の引数を組み立てる

`parts.sql_args.report.plans` を確認します。SQL パッケージを直接呼び出す箇所ごとに、
SQL に値を渡す順に `slots` が並びます。位置は 1 から数えます。
上の例では、Go の関数にはエリア、ID の順で渡し、SQL には ID、エリアの順で渡します。
1 番目の `path` は[パスの読み取り関数](path-inputs.ja.md)を指します。
2 番目のエリアはアクセス確認のときに決めた値を指定します。

1. ルートの `binding`、ハンドラー内の `call`、SQL 文の `statement`、操作名、すべての引数を元のコードと照合します。
   確認した 3 つのキーを `ShiftedArguments.prepare` に渡します。
   キーが不明なときや、呼び出し時に読むフォームや追加のパスの値に必要なブロックがないときは、関数を返しません。
   このブロックはパスの読み取り関数と同じ引数を受け取ります。
2. `inline` が真の項目は、関数が Go の引数の順に読み取ります。
   ほかのパスの値は、先に呼んだ読み取り関数の結果を使います。
   `:=` で宣言したローカル変数は、再代入やアドレスの取得が見つからない場合にたどります。
   ほかの計算や副作用、短絡評価も確認し、元の順序を保ってください。
3. 関数に `env`、リクエストごとの `state`、未指定の位置だけをキーにしたハッシュを渡します。
   すべての値がパスから取れるならハッシュは省略できます。戻り値は引数の配列です。
   認可、データベースの選択、呼び出し、トランザクションは手で移します。

パスの値がないときや不正なとき、位置に過不足があるとき、数値変換に失敗したときは、引数を返す前に例外が発生します。
Go が意図的に変換エラーを無視する場合は、その処理を手で移してください。

## 引数と読み取りをまとめて接続する

計画に `read` があれば、上の例のように `ShiftedArguments.read` を使えます。
検索が 1 つのフックに対応し、パスの型が引数と一致する場合に限ります。
書き込みは対象外です。検索結果とエラーの受け取り方は、対応する読み取りフックと同じです。

1. 確認した `binding`、`call`、`statement` を渡し、返された関数をその計画の `hook` に接続します。
   入力を先に保存する箇所では、元の位置に [パスの読み取りフック](path-inputs.ja.md)も接続します。
2. `path` のない位置だけ、`provide:` に SQL の位置をキーとする関数を指定します。
   関数は `env` と `state` を受け取ります。認可を通過した後に確定した値を使ってください。
   呼び出し内でフォームなどを参照する場合は、追加の値を読み取る Proc を `resolve:` に指定します。
   必要な値は Go の引数の順に取得します。これらの関数ではデータを変更しないでください。
3. 独自の列変換が必要なら、下の構造体の例と同じ `scanners:` を指定します。
   DB の処理をブロックに実装し、引数なしで `lookup.call` を 1 回呼びます。
   引数は SQL の順に並びます。

必要な関数やブロックがないとフックを作れず、実行前に 501 を返します。
パスの取得や整数変換の失敗、引数の型の不一致は DB のブロックに入る前に 501 で止めます。
元のコードに変換エラーを判定する分岐がある場合は、先にその分岐を通ります。

## 返された行をたどる

メソッドが 1 行分のデータとエラーを返すとき、照合した結果に `row` が付くことがあります。
SQL パッケージ内の `scan` と、補助関数があれば `helper` を確認します。
`columns` は Scan の各引数の位置を示します。`&item.Title` のように直接アドレスを渡した項目は、
`field` に名前が入ります。ほかの項目は位置だけを記録します。

HTTP ハンドラーでは、代入先の `target` と、その後の参照先 `uses` からフックをたどれます。
フィールドに対応する Scan の位置が 1 つに決まれば、`column` に入ります。
別の参照やメソッド呼び出しによる変更、NULL の扱い、ドライバーの型変換も確認してください。
構造体への読み取りをフックとして使えるのは `records` にある処理だけです。

## 一部の列を独自に変換して構造体に読み込む

[合成した Go パッケージ](../internal/sqllinks/records_test.go)と
[Ruby のフック](../internal/sqllinks/record_runtime_test.go)を一時的な SQLite で試します。

```sh
go test -count=1 -run '^TestRecordRequiresAReviewedReceiverAndAllScanners$' ./internal/sqllinks
```

テストが通ります。この例ではアクセス確認後にエリアを渡し、パスから ID を読み取り、2 列目を独自に変換します。
独自の変換を指定しなかった場合は、どのフックも実行せず 501 を返します。

1. `parts.sql_links.report.records` で対象を探し、`binding`、`hook`、検索内容、呼び出し元を確認します。
   値を 1 つ読む場合と同様に、アクセス制御、DB のラッパー、エラー分岐も確認します。
2. `ShiftedReads.record(binding, key, scanners: scanners)` に、`lookup` を 1 回呼び出すブロックを渡します。
   `key` はレポートのフックのキーです。`columns` は Scan の順に並んでいます。
   UTF-8 文字列と符号付き 64 ビット整数は直接読み取れます。DB が返す値の型を合わせてください。
   Go の `int` は 64 ビット環境を前提とします。
3. `custom` と表示された列の位置を 1 から数え、その数字をキーとするハッシュを渡します。
   例えば `unit{&item.Level}` のように、フィールドのアドレスを 1 つ包む場合です。
   各位置の `:zero` には呼び出すたびに初期値を作る関数、`:scan` には列の値を受け取る関数を指定します。
   NULL は `nil` で渡ります。成功時は `[値, nil]`、失敗時は `[値, エラー]` を返します。
   エラーには `StandardError` またはその派生クラスを使います。
   独自の変換がなければ `scanners:` は省略できます。すべての変換を移すまでフックは未接続にしてください。
4. 後続のフックでは、例のラベルを `state.fetch(key).fetch("item").fetch("Label")` で取得できます。
   変数名とフィールド名を読み取り先に合わせてください。Scan で指定したフィールドだけが対象です。
   読み取りに失敗すると、その列までの代入結果を残し、後続の列は初期値のままエラー分岐に進みます。
   ルートを接続する前に、ドライバーの型変換とエラー時の挙動を照合してください。
