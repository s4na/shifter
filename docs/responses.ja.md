# Go の応答を Rack で使う

[English](responses.md) · **日本語** · [ガイド一覧](README.ja.md)

アクセスの確認と条件分岐は自分のハンドラーに残します。
`responses to-rails` を使うと、内容が決まっている応答を Rack で呼び出せます。
どのルートで、どの確認を済ませてから呼び出すかは自分で決めます。

## 2 種類の応答を試す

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

## レポートを読む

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

## 移せる範囲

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

要確認が 0 件でも、ハンドラー全体を読んでください。どの分岐を通るか、ほかに応答を書き込む処理があるかは確定できません。
認証、認可、Cookie、ほかのヘッダー、DB 操作、ミドルウェアは自分のコードに残してください。
動的な応答、ストリーム、ルート表、逆方向の変換は対象外です。
