# Go のフックで Rails のパスを読み、JSON の項目を絞る

[English](rails-inputs.md) · **日本語** · [ガイド一覧](README.ja.md)

[Rails のアクションを移す](rails-flows.ja.md)と、処理ごとにパス変数や
[Strong Parameters のフィルター](parameters.ja.md)を Go のフックで使えます。
呼び出すタイミングとエラー処理は自分で決めます。フックを登録してもリクエスト本文の読み取りや認可は行いません。

## パス変数を読み、本文からタイトルだけを受け取る

[開発環境](development.ja.md)を用意し、リポジトリのルートで実行します。
小さな JSON を使ったテストです。データの保存はせず、アプリの処理に渡る値を確認します。

```sh
out=$(mktemp -d)
mkdir -p "$out/src/config"
cat > "$out/src/config/routes.rb" <<'RUBY'
Rails.application.routes.draw do
  post "/notes/:slug", to: "notes#create"
end
RUBY
cat > "$out/src/controller.rb" <<'RUBY'
class NotesController < ActionController::API
  def create
    accept(params[:slug], params.expect(note: [:title]))
    head :no_content
  end
end
RUBY
go run ./cmd/shifter project --partial to-go "$out/src" "$out/app"
cat > "$out/app/filter_test.go" <<'GO'
package main

import (
    "net/http"
    "net/http/httptest"
    "reflect"
    "testing"
    "example.invalid/translated/parts/flows"
)

func TestTitle(t *testing.T) {
    body := []byte(`{"note":{"title":"Day","hidden":true}}`)
    key := flows.Binding{"POST", "/notes/:slug", "notes#create"}
    h := flows.Bind(key, flows.Hooks{
        Around: func(_ *http.Request, _ flows.State, next func() http.HandlerFunc) http.HandlerFunc {
            // Trusted test data only. Check permissions here in the app.
            return next()
        },
        WithInputs: map[string]flows.InputHook{
            "controller.rb:3:5": func(_ *http.Request, _ flows.State, in flows.Inputs) flows.Outcome {
                slug, ok := in.PathValue("controller.rb:3:12")
                if !ok || slug != "day" { t.Fatal(slug, ok) }
                value, err := in.Filter("controller.rb:3:27", body)
                if err != nil || !reflect.DeepEqual(value, map[string]any{"title": "Day"}) {
                    t.Fatal(value, err)
                }
                return flows.Outcome{Choice: "continue"}
            },
        },
    })
    w := httptest.NewRecorder()
    mux := http.NewServeMux()
    mux.Handle("POST /notes/{slug}", h)
    mux.ServeHTTP(w, httptest.NewRequest("POST", "/notes/day?slug=other", nil))
    if w.Code != 204 { t.Fatal(w.Code) }
}
GO
(cd "$out/app" && go test -run '^TestTitle$' -v .)
```

`TestTitle` が成功します。クエリに `slug=other` があってもパスから `day` を取得します。
フィルターが返すのはタイトルだけで、`hidden` は含まれません。
処理を続けると、自動生成された **204** の応答を返します。

## アクションに接続する

1. `shifter-project.json` の `parts.flows.report.flows` を確認します。
   フックの `key` は文や条件全体の位置を示します。`inputs` の種類が `filter` または `path` の項目には、
   個々の呼び出し位置を示す `source` があります。ファイル、行、バイト単位の列で、同じ行の呼び出しも区別します。
   どちらのキーもコードで固定してください。
2. 対象のフックを `Steps` の代わりに `WithInputs` に登録します。
   `InputHook` はこのフック内の呼び出しだけを受け付けます。他の位置を指定すると、
   `Inputs.Filter` は `params.ErrUnknown`、`Inputs.PathValue` は空文字列と `false` を返します。
   `WithInputs` に未知のキーや重複した指定がある場合、または必要なフックがない場合は、実行前に **501** を返します。
3. 認可と処理の順序を保ちます。大きさを制限した JSON オブジェクトを渡し、
   [フィルターのエラー](parameters.ja.md#生成したコードを使う)を処理してから、結果を使う書き込みに進んでください。
   エラー応答を返して終了するには `Stop` を使います。
   1 つのフックに呼び出しが複数ある場合は、元の順序で必要なものを呼び、それぞれに元の入力を渡します。

## 使える値を確認する

各メソッドは、それを使えるフックが 1 つ以上ある場合に生成します。

`Inputs.PathValue` はルーターからパスの 1 区間を読み取ります。値がない場合や空の場合は空文字列と `false` を返します。
生成されたルーターは上の例の `ServeMux` と同じようにパス変数を設定します。クエリや本文の値で補うことはありません。
必要な型変換や入力の検証はフック内で行ってください。

そのアクションを呼ぶすべての経路に `:id` など同名のパス変数がある場合に使えます。
`params[:id]`、`params.fetch("id")`、`params.dig(:id)` のように固定のキーを 1 つ指定します。
ワイルドカード、同名の既定値、`params` の書き換えが分かった場合や、読み取った値にさらにメソッドを呼ぶ場合は対象外です。
ローカル変数やインスタンス変数に同じ値を入れてメソッドを呼ぶ場合も対象から外すことがあります。
別の処理で値が変わっていないかも確認してください。

`Inputs.Filter` はアクション内に直接書いた式と、引数のない単純なヘルパーが対象です。
`params` の上書きが見つかった場合、ヘルパーを特定できない場合、フィルターの結果に追加処理をする場合は対象外です。
独自メソッド、パラメーターの自動ラップ、パスの値、クエリやフォームは自分で確認してください。
