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
func (s *Store) Label(ctx context.Context, id int64) (string, error) {
    var title string
    err := s.db.QueryRowContext(ctx, "SELECT title FROM samples WHERE id = ?", id).Scan(&title)
    return title, err
}
GO
cat > "$out/web/web.go" <<'GO'
package web
import (
    "fmt"
    "net/http"
    "example.invalid/desk/inventory"
)
type server struct{ db *inventory.Store }
func preview(next func(http.ResponseWriter, *http.Request, int64)) http.HandlerFunc {
    return func(w http.ResponseWriter, r *http.Request) {
        if r.Header.Get("X-Preview") != "yes" { w.WriteHeader(403); return }
        next(w, r, 4)
    }
}
func (s server) show(w http.ResponseWriter, r *http.Request, id int64) {
    title, err := s.db.Label(r.Context(), id)
    if err != nil { http.NotFound(w, r); return }
    fmt.Fprint(w, title)
}
func (s server) install(m *http.ServeMux) {
    m.HandleFunc("GET /sample", preview(s.show))
}
GO
go run ./cmd/shifter project --partial --sql-root "$out/inventory" to-rails "$out/web" "$out/api"
ruby - "$out/api" <<'RUBY'
require File.expand_path("parts.rb", ARGV.fetch(0))
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
db = ActiveRecord::Base.connection
db.execute("CREATE TABLE samples(id INTEGER PRIMARY KEY, title TEXT)")
binding = ["GET", "/sample", "preview(s.show)"]
key = "web.go:15:5"
hooks = {
  "web.go:20:33" => lambda do |env, state, inner|
    next [403, {}, []] unless env["HTTP_X_PREVIEW"] == "yes"
    state[:id] = 4
    inner.call
  end,
  key => ShiftedReads.hook(binding, key) do |env, state, lookup|
    lookup.call(state.fetch(:id))
  end,
  "web.go:17:5" => lambda do |env, state|
    [200, {"content-type" => "text/plain; charset=utf-8"}, [state.fetch(key).fetch("title")]]
  end
}
env = {"REQUEST_METHOD" => "GET", "HTTP_X_PREVIEW" => "yes"}
app = ShiftedFlows.bind(binding, hooks)
p [ShiftedFlows.bind(binding).call(env).first,
   app.call(env.except("HTTP_X_PREVIEW")).first, app.call(env).first]
db.execute("INSERT INTO samples VALUES(4, 'Sky')")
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
- `reads` は `converted` に数えた補助関数の一覧です。1 つのルートに複数含まれることがあります。
  `issues` では、さらに深い呼び出しや対応する SQL 文が見つからない箇所などを確認します。
  同じ値への別の参照、遅延処理、認可、更新、トランザクションなども元のコードで確認してください。

照合する 2 つのパッケージは、同じローカルの Go モジュール内に置きます。
`go.mod` の引用符なしのモジュールパスと、実際のディレクトリに一致するインポートが必要です。
依存先の読み込みやビルドタグの解決は行いません。すべての呼び出しを追うことや、実行されるかの判定もできません。
対応が見つからなくても、データベースへの影響がないとは限りません。名前付きのルート表は対象外です。

## 確認した読み取りを接続する

値とエラーを直接代入し、エラーを nil と比べる箇所が対象です。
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
