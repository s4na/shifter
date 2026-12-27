# HTTP の応答を Go や Rack で使う

[English](responses.md) · **日本語** · [ガイド一覧](README.ja.md)

アクセスの確認と条件分岐は自分のハンドラーに残します。

## Rails の応答を Go で使う

[Rails の実行環境](development.ja.md)を用意し、リポジトリ直下で実行します。
この例では、会員かどうかを判定した結果をテスト側で用意します。

```sh
out=$(mktemp -d)
cat > "$out/controller.rb" <<'RUBY'
class NotesController < ApplicationController
  def show
    return head :forbidden unless member?
    render plain: "A note"
  end
end
RUBY
go run ./cmd/shifter responses to-go "$out"
go run ./cmd/shifter responses to-go "$out" "$out/lib"
cat > "$out/lib/example_test.go" <<'GO'
package responses

import (
    "net/http/httptest"
    "testing"
)

func TestAccess(t *testing.T) {
    deny, err := Handler("controller.rb:3:12", Options{HeadFormat: "html"})
    if err != nil { t.Fatal(err) }
    show, err := Handler("controller.rb:4:5", Options{})
    if err != nil { t.Fatal(err) }
    for _, member := range []bool{false, true} {
        w := httptest.NewRecorder()
        r := httptest.NewRequest("GET", "/notes", nil)
        if member { show(w, r) } else { deny(w, r) }
        t.Log(w.Code, w.Body.String())
    }
}
GO
(cd "$out/lib" && go test -v responses.go example_test.go)
```

応答が 2 件、要確認が 0 件と表示され、本文のない **403** と `A note` を含む **200** が順に出れば成功です。
会員かどうかを判定してキーを選ぶのは呼び出し側です。キーをリクエストから受け取らないでください。
入力を編集したら、キーを再確認します。

- Shifter はアプリを起動せず、`controller.rb` と `app/controllers` を読みます。
  コントローラーの引数のない公開メソッドから、分岐内や単純な `respond_to` ブロック内も含めて直接呼び出す応答を探します。
  `self.respond_to` も対象です。他のオブジェクトの呼び出しは除きます。
  `public def` や `public :show` にも対応します。メソッドごとに最後の公開範囲の指定を使います。
  クラスの再定義、直下の `alias` や `undef`、応答メソッドの上書きを見つけた場合は、そのコントローラー全体を要確認とします。
  親クラスや取り込んだモジュールの定義は、コントローラーの入力ファイルに含まれる範囲で確認します。
  `key` はファイル、行、バイト単位の列を表します。実行されない箇所もあるので、コントローラーとアクションを確認してください。
- 上書きを確認したコントローラーは除外します。他に解釈できない宣言がある場合は、応答候補に `review_declarations` が付きます。
  コントローラーごとに、親クラスやモジュールも含めて最初に見つかった宣言のファイルと行を `issues` に記録します。
  独自の宣言を一通り調べ、元の応答メソッドがそのまま使われていることを確認してから `--partial` を使ってください。
- `respond_to` の分岐によっては、描画前にメディア型が決まります。
  プレーンテキストは `text`、JSON は `json`、リダイレクトは `html` の分岐で移せます。
  他の組み合わせは `issues` を確認して手動で移してください。
- `head` では固定のステータスを指定します。204、205、304 以外では、選んだ形式を `HeadFormat` に `html`、`json`、`text` のいずれかで渡します。
  `render plain:` は固定の UTF-8 文字列、`render json:` はリテラルを扱えます。JSON の最上位が文字列なら、そのまま送ります。HEAD では本文を省きます。
- `redirect_to` は、半角英数字、アンダースコア、ハイフン、連続しないスラッシュで構成し、`/` で始まるサイト内の固定パスが対象です。
  ステータスは 301、302、303、307、308 のいずれかです。`Origin` には `https://example.org` のような信頼できる HTTP(S) のオリジンを設定してください。リクエストヘッダーから取得しないでください。
  必要な設定が欠けた場合やキーが見つからない場合、`Handler` はエラーを返します。
- 動的な値、未対応のオプション、確定できない遷移先は `issues` で確認します。調査に成功した場合、要確認の箇所があっても終了コードは 0 です。
  内容を確認してから `responses --partial to-go` と新しい出力先を指定すると、対応する応答をすべて生成できます。
  対応する応答が 1 件もなければ生成できません。エラー時の終了コードは 1 です。

`responses.json` と `responses.go` は公開しないでください。どの処理が実行されるかは解析だけでは確定できません。
認証、認可、コールバック、入力チェック、書き込み、Cookie やその他のヘッダーは自分で移してください。
独自の描画やシリアライズ、継承したメソッドも確認します。
[プロジェクト](projects.ja.md)ではライブラリが `parts/responses` に入ることがあります。自動で呼び出す処理は生成しません。
プロジェクトでは[名前付きルートへのリダイレクト](rails-flows.ja.md#名前付きルートにリダイレクトする)も照合します。
`responses to-go` 単体では要確認に残ります。
[フラッシュメッセージ](rails-flows.ja.md#次のリクエストにメッセージを渡す)がある応答では `Handler` はエラーを返します。
認可済みのリクエストごとに `PrepareFlash(key, options, save)` を 1 回呼びます。
遷移先を検査し、`save` にメッセージを渡してからハンドラーを返します。

## Go の応答を Rack で使う

`responses to-rails` を使うと、対応する応答を Rack で呼び出せます。
どのルートで、どの確認を済ませてから呼び出すかは自分で決めます。

### 2 種類の応答を試す

[Go と Ruby](development.ja.md) を用意し、リポジトリのルートで実行します。
この例では Ruby の JSON ライブラリを使います。サーバーの起動は不要です。
入力と出力は一時ディレクトリに置きます。

```sh
out=$(mktemp -d)
mkdir "$out/src"
cat > "$out/src/web.go" <<'GO'
package web
import (
    "io"
    "net/http"
)
func install(m *http.ServeMux) {
    m.HandleFunc("GET /sample", show)
}
func show(w http.ResponseWriter, r *http.Request) {
    if r.Header.Get("Accept") != "text/plain" {
        http.Error(w, "Need plain text", http.StatusNotAcceptable)
        return
    }
    io.WriteString(w, "Sample")
}
GO
go run ./cmd/shifter responses to-rails "$out/src"
go run ./cmd/shifter responses to-rails "$out/src" "$out/lib"
ruby - "$out/lib" <<'RUBY'
require File.expand_path("responses.rb", ARGV.fetch(0))
reject = ShiftedResponses.fetch("web.go:11:9")
show = ShiftedResponses.fetch("web.go:14:5")
app = lambda do |env|
  next reject.call(env) unless env["HTTP_ACCEPT"] == "text/plain"
  show.call(env)
end
p ["text/html", "text/plain"].map { |type|
  app.call("REQUEST_METHOD" => "GET", "HTTP_ACCEPT" => type).first
}
RUBY
```

応答が 2 件、要確認が 0 件と表示され、最後に `[406, 200]` と出れば成功です。
Ruby 側で条件を判定し、選んだ応答のステータス、ヘッダー、本文を受け取ります。
HEAD では本文が空になります。存在しないキーを指定すると `KeyError` が発生します。

### レポートを読む

ハンドラーの登録を含む Go パッケージのディレクトリを 1 つ指定します。
出力先を省略すると JSON が表示されます。調査に成功した場合、要確認の箇所があっても終了コードは 0 です。
レポートと生成したコードにはパスや応答の文面が含まれるので、公開しないでください。

- `responses` には各応答が 1 回ずつ載ります。`key` は元のファイル名、行、列です。
  元のコードを変えたらキーを再確認してください。キーは信頼できるコードで決め、リクエストから受け取らないでください。
- `bindings` は、その応答に結びつく可能性のある登録です。
  `wrapped: true` は同じパッケージの関数でハンドラーを包んでいることを示します。
  その関数を読み、ハンドラーを呼ぶ前の確認を含め、処理を引き継いでください。
- `issues` には読み飛ばした登録、未対応の応答、自分で移す必要のある処理が載ります。
  内容を確認して一部だけ生成する場合は `responses --partial to-rails` と新しい出力先を指定します。
  対応する応答が 1 件もなければ生成できません。エラー時の終了コードは 1 です。

出力先にはレポートの `responses.json` と、単独で使える `responses.rb` ができます。
自分のハンドラーを[ルート](routes.ja.md)や[プロジェクト](projects.ja.md)につなぐ前に、
アクセスを許す場合と拒む場合の両方を試してください。

### JSON の本文を使う

[Go の無名構造体](applications.ja.md#go-の構造体を-json-で返す)では、
レポートを 2 種類に分けます。どちらも項目の順番と末尾の改行を保ち、
対応する UTC の時刻は呼び出すたびに取得します。

- `json_object` では、`ShiftedResponses.fetch(key)` で Rack アプリを取得できます。
- `json_body` は、前の処理が応答の書き込み先に影響した可能性がある場合です。
  レポートの `status: 0` はステータスが未確定という意味で、クライアントには送りません。
  `issues` を確認してから `--partial` で生成し、`ShiftedResponses.json_body(key)` を呼ぶと、
  エンコーダーが書き込むバイト列だけを取得できます。元の条件判定、それまでの書き込み、
  HTTP ステータス、ヘッダー、HEAD の扱いは手で移します。`fetch` は `KeyError` を発生させ、
  生成した分岐からこの本文を自動で呼ぶことはありません。

Go と Ruby を用意し、リポジトリのルートで
[実行例](../internal/responses/json_object_test.go)を試します。`ok` が出れば成功です。

```sh
go test -count=1 -run '^TestJSONObjectAndUnresolvedWriter$' ./internal/responses
```

### 移せる範囲

通常のルート登録から、同じパッケージの HTTP ハンドラーを調べます。
同じパッケージの関数で 1 回包んだハンドラーも対象です。
値を返さない `return` の直前、またはハンドラーの末尾で直接呼び出した処理を探します。

固定のステータス、`Write([]byte(...))`、`io.WriteString`、`fmt.Fprint`、`fmt.Fprintln` で
1 回書き込む UTF-8 文字列と、定数を使った `http.Error`、`http.NotFound`、`http.Redirect` に対応します。
リダイレクト先はスラッシュ 1 つで始まるサイト内のパスに限ります。
文字列を書き込む前に直接設定した `Content-Type` やステータスも引き継げる場合があります。空の文字列からはメディア型を推測しません。
204 と 304 の応答にメディア型を指定している場合は要確認です。
ほかに移せる応答があっても、書き込み後に後処理が続いても、変換できなかった書き込みを報告します。
入れ子のブロックをたどり、すでに return した分岐は除きます。
ループ、switch、select、ラベル付きの文は読み飛ばし、そこで応答の書き込み先を使っていれば報告します。
書き込みに到達する経路によってステータスや形式が異なるときは要確認とします。

`if !check(w, input) { return }` では、判定を通過した後の固定応答を移せる場合があります。
判定する関数の中で、応答の書き込み先を直接使う呼び出しが 1 回だけあり、同じブロック内でその直後に
組み込みの `false` を返す場合が対象です。名前付きの戻り値、入れ子の関数、`defer`、ゴルーチン、
ラベル、ジャンプを使う場合は除きます。続行する経路には判定前の書き込みが引き継がれます。
ヘッダーや Cookie の値を作るときに書き込み先を使うと、応答がすでに送られた可能性があるため、その後の応答を除外します。
拒否する処理は `issues` に残ります。判定と拒否時の応答は手で実装します。
[プロジェクトのフック](flows.ja.md#判定と早期終了を-1-つのフックにまとめる)で両方をまとめて指定することもできます。

要確認が 0 件でも、ハンドラー全体を読んでください。どの分岐を通るか、ほかに応答を書き込む処理があるかは確定できません。
認証、認可、Cookie、ほかのヘッダー、DB 操作、ミドルウェアは自分のコードに残してください。
このほかの動的な応答、ストリーム、ルート表、逆方向の変換は対象外です。
