# Web アプリのルートを移す

[English](routes.md) · **日本語** · [ガイド一覧](README.ja.md)

既存のアプリからルートを取り出し、移行先の言語で HTTP リクエストを振り分けます。
移行先で各ルートにハンドラーを割り当ててください。
割り当てが欠けていると起動できません。
認証、DB 操作、コントローラー、ビュー、ミドルウェアは自動移植されません。

## 生成前に確認する

[実行環境](development.ja.md)を用意します。
Rails の宣言を展開するには Prism と Action Pack 8.1 が必要です。
対象のアプリは起動しません。
入力と生成物はローカルで扱い、リポジトリの外に保存してください。

```sh
go run ./cmd/shifter routes to-go testdata/rails
go run ./cmd/shifter routes to-rails testdata/http-go
```

Rails はアプリのルートを、Go はルーターを登録するパッケージのディレクトリを指定します。出力先を省くと、候補の一覧と、確認が必要な箇所が JSON で表示されます。

- `routes` には HTTP メソッド、パス、元の呼び出し先、ファイル、行番号が入ります。
  Rails の既定値がある場合は `defaults` に値とシンボルかどうかを記録します。
  `:key` は 1 区間、末尾の `*key` は複数区間を表します。
- `issues` には未対応の宣言や順序などの注意点が入ります。
  1 件でもあれば通常の生成は中止します。
  確認後に一部だけ移す場合は `routes --partial to-go` または `routes --partial to-rails` と指定してください。
  制約やルートの省略により、別のルートがリクエストを受けることがあります。
  公開前に元のアプリの権限と応答を個別に検証してください。

## 本番環境のルートを選ぶ

Rails の元のソースを読むときは、`routes`、`app`、`project`、`native` の直後に
`--production` を付けると、本番環境のルートを選べます。
例は `shifter routes --production to-go INPUT` です。
`--partial` と併用するときは `--production` を先に指定します。
入力のアプリを起動したり、変換するマシンの環境変数を参照したりしません。

対象はルート宣言の `if`、`unless`、`else` と後置条件です。
`Rails.env.production?` を真、`Rails.env.development?` と `Rails.env.test?` を偽として読み、
選んだ側の宣言だけを解析します。複合条件、独自の環境、`elsif`、選んだ側で未対応の宣言は要確認です。
選択は `routes.json` の `production: true` に残ります。復元時はオプションを外します。
指定しなければ、元のソースの環境分岐は従来どおり要確認です。

Rails のルートを展開するとき、`config/initializers/inflections.rb` があればテキストとして読みます。
`ActiveSupport::Inflector.inflections` のブロック内に英語の `irregular` と `acronym` の規則をリテラルで記述できます。
同じファイルに未対応の処理があると生成を止めます。[一括変換](native.ja.md)ではコントローラー、
モデル、外部キーにも同じ規則を使います。初期化ファイルは実行しません。

## Go のルート表を読む

Rails 形式のパスが Go の構造体のスライスに並んでいる場合は、
`--table` にパッケージ変数名を指定します。
指定した変数の初期値だけを読み、`Handle` や `HandleFunc` の登録は含めません。

```sh
tab=$(mktemp -d)
mkdir "$tab/pkg"
cat > "$tab/pkg/table.go" <<'GO'
package web
type Rule struct { Method, Path, Target, Action string }
var Guide = []Rule{
    {Method: "GET", Path: "/reports/~:tag(.:format)", Target: "reports", Action: "show"},
    {Method: "HEAD", Path: "/reports/~:tag(.:format)", Target: "metadata"},
}
GO
go run ./cmd/shifter routes --table Guide to-rails "$tab/pkg"
go run ./cmd/shifter routes --table Guide to-rails "$tab/pkg" "$tab/rails"
go run ./cmd/shifter routes to-go "$tab/rails" "$tab/restored"
cmp "$tab/rails/routes.json" "$tab/restored/routes.json"
```

ルートは 2 件、要確認は 0 件で、`cmp` は何も表示しません。
`/reports/~west.xml` に GET でアクセスすると `reports` が選ばれ、
`tag=west` と `format=xml` が渡ります。HEAD では `metadata` が選ばれます。
同じメソッドでは表の上から最初に一致した行を使い、
HEAD で一致する行がない場合は GET で探します。

- 各行はフィールド名を付けた構造体リテラルで書きます。
  `Method`、`Path`（または `Pattern`）、`Target`（または `Endpoint`）に
  文字列定数を指定します。`http.MethodGet` などの標準の定数も使えます。
  任意の `Action` は Rails では `route["action"]`、Go では `r.Action` として
  渡ります。呼び出し先の名前が重複する場合はこの値も使って区別してください。
- パスの末尾に `(.:format)` を付けると拡張子を省略できるルートになります。
  `:name` の直前には半角英数字、アンダースコア、ハイフン、チルダ、`@` からなる
  固定の文字列を付けられます。変数名に `controller` と `action` は使えません。
- 動的な値、行に指定した余分なフィールド、ルートへの直接の再代入は
  `issues` に記録します。`routes --partial --table Guide to-rails` を使う前に
  内容を確認してください。変換できるのは初期値だけです。別の変数を介した書き換え、
  独自の優先順位や既定値、ミドルウェア、アクセス制御は個別に確認してください。

## 生成する

```sh
out=$(mktemp -d)
go run ./cmd/shifter routes to-go testdata/rails "$out/shifted"
go run ./cmd/shifter routes to-rails testdata/http-go "$out/rails"
go build -o "$out/router.a" "$out/shifted/router.go"
ruby -c "$out/rails/config/routes.rb"
go test -count=1 -run '^TestRouter' ./cmd/shifter
```

新規ディレクトリにソースと確認用の `routes.json` を出力します。
サンプルでは両方向とも 2 件です。
ルートはソースに直接記述され、JSON は起動時に使いません。
[結合テスト](../cmd/shifter/routes_test.go) では生成したコードに実際にリクエストを渡しています。

## 逆方向に変換する

生成した直後のディレクトリをそのまま入力に使えます。次の例は上で作った `out` を使います。

```sh
go run ./cmd/shifter routes to-rails "$out/shifted" "$out/restored-rails"
go run ./cmd/shifter routes to-go "$out/rails" "$out/restored-go"
cmp "$out/shifted/routes.json" "$out/restored-rails/routes.json"
cmp "$out/rails/routes.json" "$out/restored-go/routes.json"
```

`cmp` は 2 回とも何も表示せず、終了コード **0** を返します。
登録順、メソッド、パス、元の呼び出し先と宣言位置、対応する既定値、要確認の記録を引き継ぎます。
要確認の記録がある場合、逆方向の生成にも `--partial` が必要です。
元のソースの書き方やハンドラーの実装は復元されません。

同じ版の Shifter で JSON からルーターを再生成し、コードと JSON をそれぞれバイト単位で照合します。
生成コードの末尾には、要確認の記録を含む JSON 全体の SHA-256 が入ります。
コードの編集、ファイルの追加、リンクや旧形式の出力を検出すると処理を中止します。
その場合は元のアプリから再生成してください。
この照合で確認できるのはファイル同士の整合性までです。
出所の分からない生成物は実行しないでください。

## Rails の既定値を引き継ぐ

次の例では、`GET /bins/west` に対して `zone` はパスの `west`、`format` は既定値の `json` になります。
クエリ文字列を付けてもこの 2 つの値は変わりません。

```ruby
get "bins/:zone", to: "bins#show", defaults: { zone: "north", format: :json }
```

Go では `r.PathValue("zone")` と `r.PathValue("format")` で文字列として取得します。
Rails に戻すと、既定値は元の文字列とシンボルの区別を保ちます。
`GET /bins/west.xml` の場合、`format` は拡張子の `xml` になります。
`zone` は `west` のままです。

`defaults:` オプションと `defaults` ブロックに対応します。
キーはシンボルで、`controller` と `action` は指定できません。
キーとシンボル値の名前は英字かアンダースコアで始め、続きには英数字とアンダースコアを使います。
文字列値には空文字、空白だけの値、制御文字を使えません。
未対応の値を含む宣言は `issues` に記録し、部分生成でもその宣言のルートを省きます。

## ドットと拡張子の扱いを確かめる

レポートの `path_style` に、元のルートでのドットの扱いを記録します。

| 値 | 生成したルーターの動作 |
| --- | --- |
| `rails` | Rails が省略可能な `(.:format)` を付けたルートです。`a.b.c` は `:id` に一致しません。末尾の `*path` は `a.b` を受け取り、`format` は `c` になります。 |
| `rails-no-format` | `format: false` など、暗黙の拡張子がない Rails ルートです。ドットを含む値は通常の `:id` には一致しません。`*path` は値全体を受け取ります。 |
| `go` | `{id}` などのワイルドカードは、Rails へ変換して Go に戻しても `a.b.c` 全体を 1 つの値として受け取ります。 |

個別のルートで `constraints: { band: /\d+/, id: /[0-9]+/ }` と指定すると、
各区間に使える文字を半角数字に限定できます。対象の名前を `digits` に記録します。
両方のルーターがデコード前に判定するので、先頭のゼロは残り、パーセント符号化した数字は一致しません。
ほかの正規表現、パスにない名前への制約、リソース全体への数字の制約は要確認です。
制約がない場合は `~:id` のように固定文字を前に置けます。固定文字は必須で、値には含めません。

拡張子を省略できるルートやスコープで `constraints: { format: :json }` を指定すると、
レポートの `extension` は `json` になります。`/bins/:id` では `/bins/7` と `/bins/7.json` が一致し、
`.xml` など別の拡張子なら次のルートを試します。制約だけでは既定値は付きません。
末尾がワイルドカードの場合、不一致の拡張子がその値に含まれることがあります。
拡張子には半角英数字とアンダースコアからなる文字列かシンボルを 1 つ指定します。
拡張子を受け取らないルートに設定した形式制約など、リクエスト自体への制約は要確認とします。

ルーターはパスの値をデコードする前に拡張子を切り分けます。
`a%2Eb.xml` なら、`id` は `a.b`、`format` は `xml` になります。
ルートは値を渡し、応答の形式はハンドラーが決めます。
たとえば、Rails が拡張子や `Accept` ヘッダーから応答の形式を選ぶ場合、
`head :ok` を変換したコードでは `Content-Type` が異なることがあります。
`path_style` がないレポートは従来の動作を保ちます。新しい規則を使う場合は元のソースから再生成してください。

次のコマンドで、合成データを使った[リクエストのテスト](../internal/routes/router/formats_test.go)を実行できます。

```sh
go test -count=1 -run '^TestPathStyles$' ./internal/routes/router
```

## Rack の固定応答を返す

GET の処理として、引数を 1 つ取るラムダ式を指定できます。たとえば
`->(_) { [200, { "content-type" => "application/json" }, ["[]"]] }` のように、
固定の Rack 応答だけを記述します。ステータスは 200 から 599 の範囲で、204、205、304 は対象外です。
ヘッダーは `content-type` の 1 つだけです。`application/json`、
`text/plain; charset=utf-8`、`text/html; charset=utf-8` に対応します。
本文は UTF-8 の固定文字列の配列です。JSON を解析せず、文字列を順につなぎます。
ラムダ式は実行しません。ルーターには `rack:0` のような処理名を記録します。
応答も生成するときは [app](applications.ja.md) または [project](projects.ja.md) を使います。

`scope format: false, constraints: { token: %r{[^/]+} }` を指定すると、
パスの変数が `:token` だけの経路で、ドットを含む値を 1 区間として扱います。
`path_style` は Go のワイルドカードと同じ `go` です。正規表現はこの表記だけを認識し、
入力の正規表現を実行しません。ほかの種類のパス変数と組み合わせることはできません。

```sh
go test ./internal/app -run '^TestConstantRackRoundTrip$' -count=1
```

`ok` と表示されれば成功です。[往復テスト](../internal/app/rack_test.go)では HEAD やドットを含むパスなど、
7 件の応答を Rails、Go、復元した Rails で照合します。

## Rails の GET で別のパスに転送する

コントローラーを呼ばずに、ルートの宣言だけで別のパスへ転送できます。
次の例では、転送先を `redirect:301:/latest` と `redirect:307:/pages/:slug` として記録します。

```ruby
get "old", to: redirect("/latest")
get "read/:slug", to: redirect(status: 307) { |p, r| "#{r.script_name}/pages/#{p[:slug]}" }
```

ルーターだけを生成すると転送先を記録します。[app](applications.ja.md) と
[project](projects.ja.md) は、`Gemfile.lock` にヘルスチェックと同じ
[対応版の Rails](../internal/app/railsinput/health.go) が指定されていれば、`rails_redirect` として応答まで生成します。
実行を確認したのは標準の UTF-8 を使う Rails 8.1.4.1 です。
古い版では HTML の本文を返す場合があるため、対象外の版や版が不明な場合は経路を未実装のまま残します。
生成した両言語のサーバーでは、`SHIFTER_ORIGIN` に元のリクエストを受ける信頼済みの
公開オリジンを一つ設定します。例えば `https://example.invalid` です。
HTTP または HTTPS を使い、末尾のスラッシュ、ベースパス、既定のポート番号は付けません。
転送先の決定には受信したホスト名やプロキシのヘッダーを使いません。
設定がない場合や対応しない値の場合は、Location を付けずに 501 を返します。

GET と HEAD では、設定したオリジンと新しいパスを Location に入れます。
元のクエリは引き継がず、本文は空です。ステータスは既定の 301 のほか、数値の 302、303、307、308 に対応します。
固定部分には半角英数字、`_`、`-`、`~` からなる区間を一つ以上指定します。
上のブロック形式では、パスから取得した区間を末尾に一つ追加できます。
デコード後の値に固定部分と同じ文字以外があれば、生成した処理は 501 を返します。
ルート直下に配置し、Rails 標準のルーティングを使い、保存待ちのフラッシュがないことを前提とします。
独自のミドルウェア、コントローラーからの転送、その他のブロックは対象外です。

### 個別の ID を使わずにコレクションを転送する

個々のレコードの ID に独自の制約があっても、コレクションのパスが固定の場合があります。
次の GET ではチケット番号を使いません。

```ruby
resources :tickets, only: :show, constraints: { id: TicketRules::NUMBER, format: /text|rss/ } do
  collection do
    get "window", to: redirect("/entrance")
  end
end
```

Shifter は 1 件の経路に `extensions: ["text", "rss"]` を記録します。
GET と HEAD では `/tickets/window`、`/tickets/window.text`、`/tickets/window.rss` が一致します。
`.RSS` などほかの拡張子なら次の経路を試します。親の宣言と省略した各宣言は
`issues` で確認できます。競合とアクセス制御を確認してから `--partial` を使ってください。

対象は `resources` 直下にある唯一の `collection` ブロックの先頭の宣言です。
GET のパスと転送先が固定で、ID の制約を定数で指定し、省略可能な拡張子以外に
パス変数がない場合に限ります。拡張子の候補は重複のない 2〜16 個で、
それぞれ半角英数字とアンダースコアを合わせて 64 文字まで使えます。
定数を参照したり、元の正規表現を実行したりせずに候補を読み取ります。
競合する経路、同じブロック内の動的な宣言、追加の制約があれば抽出を見送ることがあります。
外側に置けるのは、固定パスや形式だけを指定する `scope` です。
浅いネスト、独自のパス名、`get :show, on: :member` など同じパスに一致し得る
個別の経路があれば対象外です。パスや転送先のエスケープを解いた結果が
不正な UTF-8 なら、その宣言を要確認として次の経路の解析を続けます。

```sh
go test -count=1 ./internal/app -run '^TestCollectionRedirectRoundTrip$'
```

`ok` と表示されれば成功です。[合成例の試験](../internal/app/collection_redirect_test.go)では、
2 種類の ID 制約それぞれで、GET と HEAD を計 16 件試します。次の経路に進む場合も含めて、
元の Rails、Go、復元した Rails のステータス、Location、本文などを比べます。

## Go で受ける

`router.go` を独立したパッケージとして組み込み、`shifted.Bind` に関数を渡します。
次の例で `handlers` は認証を含めた `map[string]http.Handler` です。
パスの値は `r.PathValue("n")` で読み取れます。

```go
router, err := shifted.Bind(func(r shifted.Route) (http.Handler, error) {
    return handlers[r.Target], nil
})
```

起動時に必ずエラーを確認してください。Rails の宣言順で処理し、明示した HEAD のルートを GET より優先します。

## Rails で受ける

生成した `config/routes.rb` を確認し、移行先に組み込みます。
ルートを読む前に、各ルートを Rack アプリに対応付ける関数を設定します。
次の例で `handlers` はハンドラー名と認証を含めた Rack アプリの対応表です。

```ruby
Rails.application.config.x.shifted_resolver = lambda do |route|
  handlers.fetch(route.fetch("target"))
end
```

同名の関数や無名関数はファイル、行番号、メソッド、パスも使って識別してください。
パスの値は Rack 環境の `action_dispatch.request.path_parameters` に入ります。

## ルーターを返す Go の関数から登録を読み取る

`main` の最後で `http.ListenAndServe(addr, build())` を呼ぶ場合、
Shifter は `build()` や `s.build()` のような呼び出しをたどります。
新しい `http.Server` の `Handler` にこの呼び出しを直接指定し、
直後の最終行でそのサーバーの `ListenAndServe()` を呼ぶ場合も対象です。
どちらの `ListenAndServe` も `log.Fatal` の引数にできます。
ほかに指定できるのはアドレス、読み書きと待機のタイムアウト、ヘッダーの上限です。
これらの値には関数呼び出しを使えません。

関数やメソッドは引数を取らず、最初に `mux := http.NewServeMux()` でルーターを作ります。
続けて `mux.Handle` か `mux.HandleFunc` だけで登録し、最後に `mux` を
`http.Handler` か `*http.ServeMux` として返します。
ハンドラー内からルーターを参照したり、ほかの処理に渡したりする場合は対象外です。

同じ関数を別に呼び出して作ったルーターを補助関数に渡す場合、
サーバー用の登録を 1 回だけ数え、別の呼び出しを要確認として報告します。
[アプリの変換](applications.ja.md)ではハンドラーごとに処理を調べます。
直接登録した処理を移せても、未対応のミドルウェアを使う処理は未実装のまま残ります。
部分変換の結果を使う前に、要確認の箇所をすべて調べてください。

## Go の起動処理とルートパス

`main` の直下にある `if err != nil { panic(err) }` は、ルートを登録する前に起動を中止することがあります。
入口が一つで、それより前に登録、遅延実行、ゴルーチンの起動がなければ、起動に成功した場合のルートを読み取ります。
初期化と失敗時の処理は移しません。早期リターン、組み込み関数の再定義、登録後の分岐は要確認です。

パッケージ関数 `http.Handle` や `http.HandleFunc` で `GET /{piece...}` などを登録した場合、
生成した Rails でも `/` に一致し、変数には空文字が入ります。
レポートには `empty_tail: true` と記録します。独自のルーターや固定パスの下のワイルドカードには適用しません。

## 対応範囲

- Rails の `config/routes.rb` を Prism で読み、リテラルで書いた宣言を独立した Action Dispatch で展開します。
  標準の `resources`、`resource`、`namespace`、`scope`、`member`、`collection` などが対象です。
  アプリ固有の単複形、API 専用設定、名前付き URL ヘルパー、マウント位置、一般の正規表現による制約は対象外です。
  正規表現は、前述の半角数字の指定、1 区間全体を表す記法、[コレクションの拡張子の候補](#個別の-id-を使わずにコレクションを転送する)に限って読み取ります。
- Go は現在のビルド環境で有効な 1 パッケージの `HandleFunc` と `Handle` を読みます。
  登録関数の直接呼び出し、固定した文字列の連結やスライスのループを追います。
  パッケージ内で定義されたルーターは登録順に照合すると仮定します。
  外部依存や動的呼び出しは追いません。
- パスは英数字、ピリオド、ハイフン、アンダースコア、チルダを使った固定部分と、区間全体を占める変数に対応します。
  Rails の宣言と `--table` では変数の前に固定の文字列を付けられます。
  末尾スラッシュ、上記以外の空のワイルドカード、エンコード、405 応答、任意のパスの正規化までは一致を保証しません。
- 検出できない宣言は一覧にも現れない場合があります。
  起動時の登録、既存のルートとの競合、アクセス制御、処理結果は別途確認してください。
  [公開アプリでの測定範囲](../EVALUATIONS.md)も参照してください。
