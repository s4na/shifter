# Rails のアクションを少しずつ Go に移す

[English](rails-flows.md) · **日本語** · [ガイド](README.ja.md)

[アプリの部分移植](projects.ja.md)では、コントローラー内の分岐の順番と、一部の[固定応答](responses.ja.md)を Go に移せます。
残りの処理は「フック」と呼ぶ Go の関数で補います。ハンドラーをつなぐまで、対象の経路は **501** を返します。

## 2 つの経路をつないで応答を比べる

[開発環境](development.ja.md)を用意し、リポジトリのルートで次のコマンドを実行します。
[同梱のコントローラー](../demo/action_flow/controller.rb)と一時ディレクトリを使います。待ち受けポートは開きません。

```sh
ruby demo/action_flow.rb
```

最初に、処理全体を変換できた経路は **2 件中 0 件** と表示されます。どちらも手書きの処理が必要です。
[デモ](../demo/action_flow.rb)は生成したプロジェクトに[手書きのフック](../demo/action_flow/bindings.go.txt)をコピーし、
`handlers.go` の `actions` に `show()` と `index()` を登録します。
最後に `16 requests and 32 follow-up requests matched Rails` と表示されれば成功です。

[試験](../demo/action_flow/check.go.txt)では、生成したルーターに GET と HEAD を送ります。
ゲストには 403 を返します。会員の場合はクエリに `?id=unused` があってもパスの ID を使います。

| 会員のリクエスト | 最初の応答 | 次に `/items` に GET を送ったときの通知 |
| --- | --- | --- |
| `/items/absent` | `rescue Missing` から 302 | `notice` に `Missing.` |
| `/items/blocked` | 最初の分岐から 302 | `alert` に `Blocked.` |
| `/items/summary` | JSON の本文用フックで 202 | なし |
| `/items/detail` | [Jbuilder のビュー](../demo/action_flow/app/views/items/show.json.jbuilder)で 200 | なし |

HEAD では本文を返しません。各ケースの後に、同じセッションで `/items` に 2 回リクエストします。
2 回目には通知が消えていることも確認します。比較するのは、計 48 件のステータス、Content-Type、Location、本文です。
Rails ではセッション Cookie を使い、Go ではケースごとにメモリ上にセッションを用意します。
実際に使う前に、アプリに合わせて認可、レコードの検索、セッションの保存を実装してください。

## 権限のチェックを試す

[開発環境](development.ja.md)を用意し、リポジトリのルートで小さなコントローラーを作ります。
ログインの確認と会員かどうかの判定にはフックが必要です。Shifter はファイルを読み取るだけです。

```sh
out=$(mktemp -d)
mkdir -p "$out/src/config"
cat > "$out/src/config/routes.rb" <<'RUBY'
Rails.application.routes.draw do
  get "notes", to: "notes#show"
end
RUBY
cat > "$out/src/controller.rb" <<'RUBY'
class NotesController < ActionController::Base
  before_action :require_login
  def show
    return render(plain: "blocked", status: :forbidden) unless member?
    render plain: "read"
  end
end
RUBY
go run ./cmd/shifter project --partial to-go "$out/src" "$out/app"
```

`$out/app/shifter-project.json` の `parts.flows.report.flows` を見てください。
1 つのアクションに、経路が 1 件、フックが 2 件あります。
`predicate` のキー `controller.rb:4:64` は `member?` の位置です。
ファイル名、行番号、バイト単位の列番号を使います。行と列は 1 から始まり、終了位置の文字は含みません。
ソースを変えたらキーを再確認してください。

同じシェルで、テスト用に利用者の種類を変えて、両方の判定を試します。

```sh
cat > "$out/app/hooks_test.go" <<'GO'
package main

import (
    "net/http"
    "net/http/httptest"
    "strconv"
    "testing"

    "example.invalid/translated/parts/callbacks"
    "example.invalid/translated/parts/flows"
)

func TestAccess(t *testing.T) {
    key := flows.Binding{"GET", "/notes", "notes#show"}
    for role, want := range map[string]int{
        "missing": 501, "anonymous": 401, "visitor": 403, "member": 200,
    } {
        hooks := flows.Hooks{
            Around: callbacks.Bind(key[2], callbacks.Hooks[flows.State]{
                Before: map[string]func(*http.Request, flows.State) callbacks.Decision{
                    "require_login": func(*http.Request, flows.State) callbacks.Decision {
                        if role == "anonymous" {
                            deny := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(401) }
                            return callbacks.Decision{Stop: deny}
                        }
                        return callbacks.Decision{Continue: true}
                    },
                },
            }),
            Steps: map[string]flows.Hook{
                "controller.rb:4:64": func(*http.Request, flows.State) flows.Outcome {
                    return flows.Outcome{Choice: strconv.FormatBool(role == "member")}
                },
            },
        }
        if role == "missing" {
            hooks.Steps = nil
        }
        w := httptest.NewRecorder()
        flows.Bind(key, hooks).ServeHTTP(w, httptest.NewRequest("GET", "/notes", nil))
        if w.Code != want {
            t.Fatalf("%s got %d, want %d", role, w.Code, want)
        }
    }
}
GO
(cd "$out/app" && go test -v -run '^TestAccess$' .)
```

`TestAccess` が成功します。フックが欠けていればアクション全体が 501 で止まります。
ログイン前なら前処理が 401 を返します。ログイン後は一般の利用者に 403、会員に 200 を返します。
この例ではテスト用に値を決めています。実際の利用者とその権限は、認証結果をもとにサーバー側で確認してください。

## コールバックの順番を確かめる

`parts.callbacks.report.chains` は未実装の経路をコントローラーとアクションごとにまとめます。
`steps` は対象のアクションに残る登録の順番です。ファイルと行、条件を確認してください。
各項目の `issues` は同じレポートの `issues` にある要確認箇所の番号で、0 から始まります。
未解決の宣言があると、すでに読めた登録でも取り消されたり順番が変わったりする可能性があります。

- 名前付きの `before_action`、`around_action`、`after_action`、先頭や末尾への追加、静的な除外を追います。
  `only` と `except` を適用し、同じ種類と名前の再登録では以前の登録を置き換えます。
  継承元と、単純な `ActiveSupport::Concern` の `included` ブロックも調べます。
- `converted` は宣言がすべて解決でき、手順か対応する例外処理が残った対象数です。
  0 件なら `parts/callbacks` のパッケージはありません。動的な設定、不明なクラス宣言、
  ブロックで定義したコールバックなどがある対象は実行できません。
- 上の例のように、確認済みの `controller#action` を `callbacks.Bind` に渡します。
  メソッドの中身は自分で移します。`Before` は続行か応答の片方を返し、
  `Around` は同期的に 1 回だけ次の処理を呼ぶか、その場で応答を返します。
  `After` は内側の処理から戻るときに逆順に実行します。
  `Before` の打ち切り後には実行しません。名前付きの `if` と `unless` は、
  副作用のない `Conditions` に真偽値とエラーを返す関数を登録します。
- 未知の対象やフック不足で結び付けた処理は 501 を返します。条件判定のエラーも 501 です。
  認証、初期化、例外、ミドルウェア、フレームワーク内部で追加される処理は別途確認してください。
  ルートを自動では有効にしません。

### ヘッダーと例外処理を確認する

```sh
go test ./internal/callbacks -run '^TestInheritedHeaderAndRescue$' -count=1
```

ヘッダーがない場合と空の場合、アクションの前や途中で失敗する場合など、
5 件のリクエストで Rails と生成した Go の動作を比べます。

- 条件のないメソッドに対し、`skip_before_action` で `if` か `unless` と
  `-> { request.has_header?("HTTP_X_BADGE") }` のようなラムダを 1 つ使えます。
  サーバーやプロキシが `X-` ヘッダーを Rack のキーにどう対応させるか確認してから
  `HeaderPresence: true` を指定します。値が空でもヘッダーは存在すると判定します。
  アンダースコアを含む紛らわしい表記は 501 です。認証処理は自分で実装します。
- 継承元を含めて `rescue_from` を 1 つ扱えます。例外を定数で列挙し、単純な ASCII 文字列の
  固定 JSON オブジェクトと 400〜599 の数値を返す形です。接続前に各例外名に対応する
  Go のエラーを `Exceptions` に登録します。フックやアクションが HTTP ハンドラーを
  返す前に、同期的に `callbacks.Raise(err)` を呼びます。別のゴルーチンや返した
  ハンドラーの中では呼べません。未実行の事後処理も含めて処理を止め、
  `errors.Is` で一致すれば宣言した応答を、一致しなければ 501 を返します。
  内側の処理が応答を返した後に呼ぶと 501 です。すでに起きた副作用は取り消せません。
  無関係なパニックは呼び出し元に伝わります。

## 確認した経路に接続する

同じアクションへ複数の経路から到達できる場合も、処理の定義は 1 つです。
`bindings` にある元のメソッド、パスのパターン、呼び出し先の 3 要素をそのままコードで指定します。
キーやリダイレクトのオリジンにはリクエストの値を使わないでください。

上の例では、リクエストごとに実際の権限を確認する `noteHooks(target string) flows.Hooks` を実装します。
`callbacks.Bind` には `target` を渡します。`handlers.go` の `manualHandlers` で空の `actions` を次の 2 行に置き換えます。

```go
key := Binding{"GET", "/notes", "notes#show"}
actions := []FlowBinding{{Key: key, Hooks: noteHooks(key.Target)}}
```

サーバーは起動時に `flows.Bind` を呼び、同じキーで実行する処理を選びます。
ルーターがパスの値を渡し、GET に対する HEAD も受け付けます。別の経路でも使う場合は個別に登録してください。
`actions` に同じキーを複数回登録した場合や、[手書きのハンドラー](projects.ja.md#残りの処理を接続する)とキーが重複した場合、
その経路ではどちらの処理も実行せず **501** を返します。

## 処理の順番を読み、フックをつなぐ

コントローラー内にコールバックが見当たらなくても `Around` は必須です。
継承元の処理、認可、ミドルウェア、例外、トランザクションを確認します。
その場で応答するならハンドラーを返します。先に進むなら `next()` でアクションを 1 回実行し、
必要に応じて返されたハンドラーに処理を加えます。`State` はリクエストごとに新しく作られ、フック間で共有できます。

ほかのフックは通らない分岐も含めて用意します。
[形式とオリジンの設定を共有](#応答形式の選択とリダイレクト先の設定を共有する)する場合を除き、キーごとに `Steps` に登録します。
対応するパス変数や入力フィルターがある場合は、代わりに [`WithInputs`](rails-inputs.ja.md) に登録できます。
末尾の `render` では[生成済みのビュー](#json-の応答を返す)や[本文用のフック](#json-や平文の本文を渡す)を使える場合があります。
同じキーは 1 箇所だけに登録してください。
応答を返して終えるなら `Outcome{Stop: handler}` を使います。続ける場合は下表のとおり `Choice` だけを指定します。
エラーになった場合は [`rescue` 節を選ぶ](#rescue-節を選ぶ)こともできます。

| フック | 実装すること |
| --- | --- |
| `predicate` | 条件式を評価し `"true"` または `"false"` を返します。`unless` の反転は Shifter が行います。 |
| `run` | 元の文を実行し `"continue"` を返します。 |
| `finish` | 暗黙の描画も含め、最後の処理と応答を `Stop` で渡します。 |
| `format` | リクエストに応じて形式を選び、`"json"` など一覧にある名前を返します。 |
| `head_format` | この応答の形式を `"html"`、`"json"`、`"text"` から選びます。 |
| `origin` | 遷移先の信頼できるオリジンを渡します。 |
| `segment` | 認可済みのパスの値を半角英数字、アンダースコア、ハイフンだけで渡します。 |
| `flash` | [メッセージの保存処理](#次のリクエストにメッセージを渡す)を `WithFlash` に登録します。 |

フック内の `params`、[入力フィルター](parameters.ja.md)の呼び出し、データを読む可能性がある箇所もレポートに載ります。
メソッド名だけでは取得すべきレコードは分かりません。
元のコードを確かめて、読み書きやエラー処理、入力チェックの順番を保ってください。

## 応答形式の選択とリダイレクト先の設定を共有する

アクションを確認し、`hooks.StandardFormats = true` を指定すると、すべての
`format` と `head_format` を生成した処理に任せられます。
`hooks.RedirectOrigin = "https://example.invalid"` を指定すると、
すべての `origin` に同じ信頼済みの HTTP(S) オリジンを使います。
パス、認証情報、クエリ、フラグメントは付けません。ポートを付けるなら 1 から 65535 の範囲で指定します。
オリジンをリクエストヘッダーから取得しないでください。
各フィールドは対応する処理を生成した場合にだけ使えます。片方だけでも両方でも指定できます。
対応するフックは `Steps` から外します。重複、使われない設定、フックの不足があれば、
コールバックの前に **501** を返します。`Around` と各分岐の認可、パス引数、通知の保存などは引き続き必要です。

`Around` から `next` を呼ぶと、アクションを始める前に次の順で形式を調べます。

1. ルーターが渡す拡張子または既定値、クエリの `format`、本文の最上位の `format` の順に確認します。
   必要な場合に限り、JSON オブジェクトか URL エンコードしたフォームを 1 MiB まで読みます。
   上限を超えたかどうかを調べるために、さらに 1 バイト読みます。後続の処理で元の本文を読み取れます。
2. 指定がなければ、1 つの `Accept` ヘッダーを先頭から読みます。
   HTML、JSON、平文、YAML、Turbo Stream に対応します。元のアプリで MIME タイプの登録を確認してください。
   `head` で Content-Type を付ける場合に使えるのは、HTML、JSON、平文です。
   ヘッダーがない場合や、`application/json, */*` のようにブラウザーが送る形式では、
   デコード前のパスの拡張子を調べます。`format: false` のワイルドカードでも
   `/bundle/item.json` なら JSON を選びます。`Accept: text/plain` の明示があれば平文が優先です。
   拡張子がなければ HTML を使います。
   `*/*` 単独なら、`respond_to` で最初に宣言した分岐を選びます。レポートの `wildcard` で確認できます。
   `head` 単独なら `*/*` には HTML を使います。
3. リクエストの候補のうち、アクションが対応する最初の形式を選びます。
   候補を読み取れない場合は最初の処理の前に、対応する分岐がない場合はその分岐で **501** を返します。
   入れ子の `respond_to` で外側と異なる形式を選んだ場合は、内側の分岐を実行する前に **501** を返します。
   分岐の前の処理はすでに実行されている場合があります。
   独自の形式、重み付きの候補、XHR の既定値、入力や本文をすでに読み取ったり変更したりする場合は、
   手書きのフックを使ってください。

同梱の合成したコントローラーで[比較テスト](../cmd/shifter/rails_flows_test.go)を実行します。

```sh
go test -count=1 ./cmd/shifter -run '^TestRailsFlow(PreservesOrderAndReturns|NestedFormats)$'
```

`ok` と表示されれば成功です。手書きのフックを使った場合と、この設定を使った場合の両方で、
GET と POST の計 32 件を Rails と比べます。実行順、ステータス、Content-Type、Location、本文を確認します。

## 名前付きルートにリダイレクトする

`project --partial to-go` ではルート名と応答候補を照合します。
次の例はリポジトリのルートで単独で実行できます。テスト用の値を使い、レコードの取得や認可を省略しています。

```sh
out=$(mktemp -d)
mkdir -p "$out/src/config"
cat > "$out/src/config/routes.rb" <<'RUBY'
Rails.application.routes.draw do
  get "/go", to: "notes#go"
  get "/cards/:id", to: "cards#show", as: :card
end
RUBY
cat > "$out/src/controller.rb" <<'RUBY'
class NotesController < ApplicationController
  def go
    redirect_to card_path(@card), status: :see_other
  end
end
RUBY
go run ./cmd/shifter project --partial to-go "$out/src" "$out/app"
cat > "$out/app/redirect_test.go" <<'GO'
package main

import (
    "net/http"
    "net/http/httptest"
    "testing"

    "example.invalid/translated/parts/flows"
)

func TestMove(t *testing.T) {
    key := flows.Binding{"GET", "/go", "notes#go"}
    for value, status := range map[string]int{"item-7": 303, "a/b": 501} {
        h := flows.Bind(key, flows.Hooks{
            Around: func(_ *http.Request, s flows.State, next func() http.HandlerFunc) http.HandlerFunc {
                s["card"] = value
                return next()
            },
            Steps: map[string]flows.Hook{
                "controller.rb:3:27": func(_ *http.Request, s flows.State) flows.Outcome {
                    return flows.Outcome{Choice: s["card"].(string)}
                },
                "controller.rb:3:5": func(*http.Request, flows.State) flows.Outcome {
                    return flows.Outcome{Choice: "https://example.org"}
                },
            },
        })
        w := httptest.NewRecorder()
        h.ServeHTTP(w, httptest.NewRequest("GET", "/go", nil))
        expected := ""
        if status == 303 {
            expected = "https://example.org/cards/item-7"
        }
        if w.Code != status || w.Header().Get("Location") != expected {
            t.Fatal(w.Code, w.Header())
        }
    }
}
GO
(cd "$out/app" && go test -v -run '^TestMove$' .)
```

`TestMove` が成功します。最初の値では **303** と
`Location: https://example.org/cards/item-7` が返ります。
スラッシュを含む値では **501** となり、Location ヘッダーは付きません。

[応答レポート](responses.ja.md#rails-の応答を-go-で使う)の `helper`、元の引数、経路、`review_declarations` を確認します。
標準の `_path`、`_url` ヘルパーで、パスが固定か、1 区間だけを引数で決める場合に対応します。
引数にはローカル変数、インスタンス変数、引数のない単純な呼び出しを使えます。
`segment` フックで認可済みの `to_param` の値を渡し、`origin` に HTTP(S) のオリジンを設定します。
実行順は `segment`、`origin` です。`route_redirect` を直接呼ぶ場合は、`responses.Options` に `Segment` と `Origin` の両方を指定します。

サイトのルートで、標準の URL 生成を使う場合が対象です。`self` を付けたヘルパーも使えます。
`default_url_options` が `host`、`port`、`protocol` だけを指定するハッシュを返す場合、その選択を `origin` に実装します。
相対パスと絶対 URL のどちらでもオリジンを確認してください。解析したファイル以外での設定変更やメソッドの上書きも調べます。
ルートの既定値や形式制約、クエリ、フラグメント、ワイルドカード、複数の引数は対象外です。
`:host` や `:anchor` のように URL の設定項目と同じ名前のパス変数も遷移先には使えません。
取り出せなかった経路や動的な宣言も調べてからハンドラーを接続してください。

### 次のリクエストにメッセージを渡す

`ActionController::Base` を継承するコントローラーで名前付きルートに移る場合、
`notice:` か `alert:` の一方に文字列リテラルを指定できます。応答レポートの `flash` を確認してください。
式展開、動的なメッセージ、`flash:` のハッシュ、API 専用コントローラーは対象外です。
コントローラーや継承元、取り込んだモジュール内で `_flash_types` を参照した場合も候補から外します。
外部ライブラリやアプリ全体の設定でメッセージの種類を変更していないか、別途確認してください。

通常のオリジンやパスのフックに加え、`flash` のキーを使って `WithFlash[site]` に保存処理を登録します。
引数はリクエスト、共有する状態、`Kind` と `Message` を持つ `responses.Flash` です。
セッションを扱うミドルウェアと独自のフラッシュ処理を確認してから接続します。
同じ利用者の次のリクエストでメッセージを表示できるよう、保存と期限管理を実装してください。
Shifter はセッションの保存先を用意しません。

生成した処理は遷移先を検査してから保存処理を呼びます。保存処理がなければ、ほかのフックも実行しません。
保存時にエラーを返すと、リダイレクトせずに 501 を返します。それまでの書き込みは元に戻りません。

```sh
go test -count=1 ./cmd/shifter -run '^TestRailsFlashRedirects$'
```

成功すると `ok` と表示されます。[Rails の合成例](../cmd/shifter/rails_flash_test.go)では、
GET と HEAD、権限、処理結果を組み合わせた 8 件を試します。
[Go の試験](../cmd/shifter/testdata/rails_flash_test.go)では、応答と、Rails が次のリクエストで渡すメッセージを比べます。
本番のセッション保存は試験の対象外です。

## JSON の応答を返す

`ActionController::Base` を継承するコントローラーでは、`finish` のフックに
`view.name` と `view.status` が付く場合があります。生成済みの [Jbuilder ビュー](views.ja.md)の候補です。
最後に `render :index, status: :accepted` などを指定できます。
空のアクション、末尾がインスタンス変数への代入のアクション、ブロックがない `format.json` では、
同名のビューがあれば `implicit` を付けます。代入の処理には別途フックが必要です。
ステータスやヘッダー、応答本文に直接触れる場合、ビューと固定応答を自動で使う候補から外れることがあります。
ヘルパーやコールバックを経由した変更も個別に確認してください。

接続前に JSON を返す条件、バリアント、レイアウト、権限を確認します。
確認した終了位置のキーを使い、`WithViews[site]` に入力、任意のヘルパー実装、エラーを返す関数を渡してください。
同じキーを `Steps` や `WithInputs` に重ねて登録できません。独自の応答にする場合は `Steps` だけを使います。
入力の不足やヘルパーのエラーがあれば、JSON を途中まで返さずに 501 とします。
[4 件の接続例](../demo/view_actions/check.go.txt)を確認し、Jbuilder をインストールした環境で合成例を実行します。

```sh
ruby demo/view_actions.rb
```

`16 Rails responses matched Go` と表示されます。閲覧を許可する場合と拒否する場合で、ステータス、
Content-Type、読み込んだ JSON を比べます。デモでは権限とデータを扱うフックを用意し、
接続した関数を呼び出します。フックが不足する場合と HEAD も確認します。サーバーの 4 経路は未接続のままです。

## JSON や平文の本文を渡す

末尾の `render json:` や `render plain:` が変数やメソッドの戻り値を使う場合は、`finish` のフックの `body` を調べます。
`body.source` に示された式、`body.kind` の形式、`body.status` のステータスを確認してください。
ステータスが固定で、本文を返せる場合が対象です。描画のオプションを追加する場合や、
形式が一致しない場合、応答を直接変更する場合は対象から外れることがあります。

`body.header` があれば[ヘッダーと本文を一緒に渡します](#独自のヘッダーと本文を一緒に送る)。
それ以外の場合は **フックのキー**を使って `WithBodies` に関数を登録します。
引数はリクエスト、共有する状態、[その処理で使う入力](rails-inputs.ja.md)です。
権限を確認してから、UTF-8 の本文全体を `[]byte` で返してください。
JSON の項目名や値を省略する条件など、元のアプリの出力方法を保ちます。
ハンドラーがステータスと Content-Type を設定し、本文をそのまま送ります。HEAD では本文を送りません。
本文は検査前にコピーするので、`Around` で `next()` が戻った後にフックのバッファーを再利用できます。
`WithHeaderBodies` でも同じです。

エラー、nil のスライス、不正な UTF-8 や JSON を返すと 501 になります。空の平文は `[]byte("")` で渡します。
`rescue` 節を選ぶ場合や独自のエラー応答を返す場合は、`WithBodies` の代わりに `Steps` または `WithInputs` を使います。

リポジトリのルートで[コントローラー](../cmd/shifter/rails_bodies_test.go)と
[Go のフック](../cmd/shifter/testdata/rails_bodies_test.go)を比較します。

```sh
go test -count=1 ./cmd/shifter -run '^TestRailsDynamicResponseBodies$'
```

GET、HEAD、POST、アクセス拒否、パス変数、入力の絞り込みを含む 26 件を比較します。
フックの登録ミスや不正な本文を拒否する試験にも通ると `ok` と表示されます。

### 最後に呼ぶメソッドをたどる

アクションの最後で同じコントローラーの別のメソッドを呼ぶ場合は、`body.call` を探します。
`source` は呼び出し位置、`target` は定義位置です。動的な JSON または平文の描画で終わる
アクションや非公開メソッドを、直接呼び出す場合に限り 1 段だけたどります。
`Around` は元のアクションに設定します。Ruby で別のアクションをメソッドとして呼んでも、
そのアクションのコールバックは再実行されません。

呼び出し前の処理もメソッド内の処理も、元の順序どおりにフックを用意します。
`WithBodies` には最後の描画のキーを使います。引数が真偽値の定数 1 つなら、
`in.BoolArgument()` はその値と `true` を返します。引数がないときは `false, false` です。
メソッドの上書き、パラメーターの変更、間接的な副作用を確認してください。
ローカル変数を保存するキーはメソッドごとに分けます。呼び先では、元のアクションの
パスやフィルターの対応付けを引き継ぎません。ミックスインがある場合、定義を特定できない場合、
引数が動的な場合や描画前に引数を使う場合は、呼び出し全体を手作業で移すことがあります。

[コントローラー](../cmd/shifter/rails_tail_test.go)と[フック](../cmd/shifter/testdata/rails_tail_test.go)を比較します。

```sh
go test -count=1 ./cmd/shifter -run '^TestRailsTerminalCalls$'
```

早期終了、真偽値の両方、権限による拒否を含む GET と HEAD の計 24 件が一致すると `ok` と表示されます。
呼び先のフックが 1 つでも足りない場合は、コールバックを実行する前に 501 を返します。

### 独自のヘッダーと本文を一緒に送る

`response.set_header("X-Edition", edition)` の直後で動的な本文を描画する場合は、
ヘッダーと本文を一緒に移せます。ヘッダー名は文字列リテラルにします。
`X-` または `x-` で始め、半角英数字のまとまりをハイフンで区切ります。
値にはローカル変数を使います。ほかにも応答を直接操作している場合は対象外です。

`body.header.source` の位置を読み、ミドルウェアやプロキシの設定と照らし合わせて
ヘッダーの扱いを確認します。`Around` と描画前のすべてのフックが必要です。
多重代入は 1 つの `run` フックで 1 回だけ実行し、結果を共有状態に保存します。
最後の描画のキーには `WithHeaderBodies` だけを登録します。
`flows.HeaderBody` に確認済みの名前と完全に一致する `Name`、送信を許可した値 `Value`、
本文全体 `Body` を入れ、エラーには nil を返します。リクエストからヘッダー名を決めないでください。
値は表示可能な ASCII 文字だけを使い、空文字列や前後の空白を避けます。
ハンドラーは送信前にヘッダーと本文の両方を検査します。名前の不一致、値や本文の不備、
エラーがあれば 501 を返します。HEAD でもヘッダーを送ります。

[コントローラー](../cmd/shifter/rails_header_body_test.go)と[フック](../cmd/shifter/testdata/rails_header_body_test.go)を比較します。

```sh
go test -count=1 ./cmd/shifter -run '^TestRailsCustomHeaderBody$'
```

GET と HEAD の計 8 件で、権限、処理順、ステータス、ヘッダー、Content-Type、本文を比べます。
フックが不足する場合や応答に不備がある場合に独自のヘッダーを送らないことも確認し、
すべてに通ると `ok` と表示されます。

## rescue 節を選ぶ

メソッド直下に `rescue` 節があれば、レポートの `rescues` を上から順に読みます。
各節には例外のクラス名、指定があればローカル変数名、処理の順番、ソース位置のキーが載ります。
クラス名と継承関係を確認し、失敗した処理のフックで最初に一致する節を選んでください。
一致しなければ `Stop` でエラーに対処します。Shifter は Ruby のクラスを読み込まず、Go の panic も捕捉しません。

[コントローラーの例](../cmd/shifter/rails_rescue_test.go)では、検索時に `Missing` または `Deleted` が発生すると、
[Go のフック](../cmd/shifter/testdata/rails_rescue_test.go)が次の処理で使うメッセージを `s["problem"]` に入れて、
`flows.Outcome{Rescue: "controller.rb:8:3"}` を返します。残りの通常処理を飛ばし、同じ状態でその節だけを実行します。
キーは自分のレポートで確認してください。`Rescue` とほかの結果を同時に指定すると 501 を返します。
存在しないキーを渡した場合や、例外処理の中で再び節を選んだ場合も同様です。

```sh
go test -count=1 ./cmd/shifter -run '^TestRailsMethodRescue$'
```

10 件のステータス、Content-Type、本文、処理順が一致し、不正な結果とフック不足の試験にも通ると `ok` と表示されます。

通常処理に操作用のフックがあり、各節に例外のクラス名が明記されている場合が対象です。
入れ子の `rescue`、`retry`、例外処理の `else`、`ensure` には対応していません。
例外が起きる前に応答の形式を選ぶ可能性があるときは、Content-Type を確認して例外時の応答を手で実装してください。

## 移せる範囲を確認する

コントローラーが直接定義した、引数のない公開アクションを 1 つ特定できる場合が対象です。
単純な `if`、`unless`、早期リターン、末尾の `respond_to` で形式を列挙する場合に対応します。
自動で呼び出せる固定応答は、そこで処理が終わるものに限ります。
接続前に[応答のレポート](responses.ja.md)の `review_declarations` を確認し、
メソッドの上書き、動的な定義、独自の描画を調べてください。
候補が複数ある場合や、繰り返し、入れ子の例外処理、応答後に続く処理がある場合は `issues` に残ります。
移せる分岐、例外処理、パス変数、入力フィルター、応答が 1 つもない場合も同様です。

フックが足りなければ、最初の処理を呼ぶ前に 501 になります。
実行中に誤った値を返した場合も 501 になり得ますが、それまでの変更は自動で元に戻りません。
公開前に、許可と拒否、エラー、保存内容、実行順、ステータス、ヘッダー、本文を隔離したテスト環境で比較してください。
