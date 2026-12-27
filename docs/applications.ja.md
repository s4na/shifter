# Go や Rails の HTTP サーバーを生成する

[English](applications.md) · **日本語** · [ガイド一覧](README.ja.md)

`shifter app` はルート、アクション、モデル、スキーマを照合し、処理を最後まで追えたルートについて、HTTP の受付から SQL の実行、応答までのコードを生成します。
変換中に入力アプリの起動や DB への接続は行いません。

ライブラリも一緒に生成する方法は[アプリの部分移植](projects.ja.md)を参照してください。

Rails のソースから[本番環境のルートを選ぶ](routes.ja.md#本番環境のルートを選ぶ)には、`app` の直後に `--production` を指定します。

## Rails から Go のサーバーを生成する

[実行環境](development.ja.md)を用意します。
SQLite を使う Go サーバーのビルドには cgo と C コンパイラーが必要です。
SQLite ドライバーが手元にない場合は、初回のビルド時に Go が取得します。
以下はリポジトリ直下で実行してください。

```sh
out=$(mktemp -d)
go build -o "$out/shifter" ./cmd/shifter
"$out/shifter" app to-go demo/rails
"$out/shifter" app to-go demo/rails "$out/server"
ruby -rsqlite3 -e '
  db = SQLite3::Database.new(ARGV.fetch(0))
  db.execute_batch(File.read("demo/go/schema.sql"))
  db.execute("INSERT INTO lamps VALUES (?, ?, ?)", [1, "east", 60])
' "$out/sample.db"
(cd "$out/server" && SHIFTER_DB="$out/sample.db" PORT=3000 go run .)
```

`127.0.0.1:3000` と表示されたら、別の端末から一覧、1 件の詳細、存在しない ID を順にリクエストします。
期待するステータスは **200**、**200**、**404** です。

```sh
curl -i http://127.0.0.1:3000/halls/east/lamps
curl -i http://127.0.0.1:3000/lamps/1
curl -i http://127.0.0.1:3000/lamps/2
```

確認を終えたら最初の端末で Ctrl+C を押してサーバーを止めてください。

生成した Go モジュールには `main.go` と `shifted/router.go` が含まれます。
起動時には既存の SQLite ファイルを読み取り専用で開き、ループバックで待ち受けます。
テスト用には直接 `Handler(db)` に読み取り専用の接続を渡せます。
DB を使わないアプリでは `SHIFTER_DB` は不要です。

## 変換できる範囲を確認する

出力先を省くと JSON に `routes`（検出したルート）、`endpoints`（処理を変換できたルート）、`issues`（未対応箇所）が出ます。
出力先には存在しないディレクトリを指定します。
生成後も `shifter.json` で同じ情報を確認できます。
SQL や応答に機密情報が含まれる可能性があるため、生成物はローカルに保管してください。

- `config/routes.rb` と `app/controllers`（小規模な例では `controller.rb`）から GET を追います。
  `render plain:`、静的な `render json:`、`head` に対応します。
- `db/schema.rb` と `app/models` があれば、対応する型のテーブルで `all`、ハッシュ条件や単純な比較の `where`、`where.not`、`order`、`limit`、`offset`、単純なスコープ、`first`、`take`、`find_by` を扱えます。
  パス変数は SQL の値としてバインドします。
  検索結果の JSON、列の `only` と `except`、レコードが見つからない場合の静的な 404 分岐も対象です。
- 対象のアクションで動く `before_action` が 1 件で、検索結果を読み込むだけなら変換できます。
  [書き込みのデモ](../demo/writes/app/controllers/bulbs_controller.rb)のように、同じコントローラーの引数なしの非公開メソッドを指定します。
  `only` と `except` には固定のアクション名が使えます。検索結果をインスタンス変数に入れ、アクションで使います。
  GET の場合は `unless @record` で決まった JSON オブジェクトと 404 を返せます。
  更新と削除はパスから得た主キーで `find` します。作成の前に動く処理は対象外です。
- 認可処理、その他のコールバック、独自のシリアライズ、任意の継承や DSL、下記以外のビューは変換しません。
  未対応箇所がある場合は生成を止めます。
  `app --partial to-go` は変換できたルートだけを実装し、検出済みの未対応ルートには 501 を返します。
  検出できないルートは保護できません。
- この例で `/lamps/1.json` にアクセスすると、`id` は `1`、`format` は `json` になります。
  [ドットと拡張子の扱い](routes.ja.md#ドットと拡張子の扱いを確かめる)も確認してください。
  Rails が拡張子や `Accept` ヘッダーから応答の形式を選ぶ場合、`head` を変換したコードでは `Content-Type` が異なることがあります。
  不正なパス、アプリ全体の設定やミドルウェア、DB エラーの詳細も異なる場合があります。
  変換後は生成物をレビューし、隔離したテストデータで HTTP 応答やアクセス制御を確認してください。

## 主キーで 1 件を検索し、見つからない場合に JSON と 404 を返す

整数の主キー `id` を持つモデルなら、GET のパス変数を `find` に渡せます。
次の例では、レコードが見つかるとラベルを含む JSON と 200 を返します。
見つからなければ、固定の JSON オブジェクトと 404 を返します。

```ruby
def show
  item = Item.find(params[:id])
  render json: item, only: :label
rescue ActiveRecord::RecordNotFound
  render json: { error: "missing" }, status: :not_found
end
```

レコードをローカル変数やインスタンス変数に入れるか、`render json:` に
検索式を直接書きます。`only` または `except` で列を選べます。
メソッド全体か、処理をまとめた 1 つの `begin` ブロックで
`ActiveRecord::RecordNotFound` だけを捕捉し、固定の JSON オブジェクトを返してください。
追加の処理、先に読み込むコールバック、例外を受け取る変数、別の例外処理、
`else`、`ensure`、暗黙のエラー応答には対応していません。

## 親に属するレコードを一覧で返す

Rails の GET で親を調べ、見つからなければ固定の JSON オブジェクトと 404 を返し、
見つかれば `has_many` で子の一覧を返せます。親があり、条件に合う子がなければ空の配列になります。
[2 つのアクション](../demo/related/app/controllers/books_controller.rb)では、
アクション内で親を調べる場合と、非公開メソッドで先に読み込む場合を試せます。

```sh
ruby demo/full.rb --related
```

成功すると `9 GET cases and SQLite rows passed at all 3 stages` と表示されます。
親のない子、子のない親、存在しない ID、絞り込みを含みます。`--equiv` を加えると
Equivalence で 3 段階の全組み合わせを比較します。

パスの整数を `find_by(id: params[:shelf_id])` で検索し、決まった関連名で子を読みます。
子には対になる `belongs_to` を宣言できます。テーブルと外部キーは標準の命名規則に従ってください。
先頭の引数で親を検索し、取得した ID を子の検索に使います。2 回の検索は別々に行い、
トランザクションは追加しません。同時更新の影響は個別に確認してください。
関連のオプション、両モデルの独自スコープ、中間テーブル経由の結合、関連を通した書き込みは対象外です。

## Jbuilder で検索結果を返す

`ActionController::Base` のアクションで検索結果を 1 つのインスタンス変数に入れ、
`render formats: [:json], layout: false` で返します。
一覧と、見つからない場合に決まった 404 応答を返す単一レコードに対応します。
[コントローラーの例](../demo/view_app/app/controllers/lamps_controller.rb)を参照してください。

`.json.jbuilder` が一意に決まり、各項目がモデルの属性を直接読む場合に変換できます。
`json.extract!`、出力キーの変更、`json.array!` のブロック、1 段の部分テンプレートに対応します。
生成したサーバーは必要な列を取得して JSON のキーを付けます。
Jbuilder は既定の設定で使ってください。
ヘルパー、計算、キャッシュ、同じ名前の別テンプレート、暗黙の描画、独自の検索パスは対象外です。
JSON の組み立てだけなら[単体の変換](views.ja.md)が扱える形もあります。

```sh
ruby demo/full.rb --views
```

このデモでは一時ディレクトリに Rails の例をコピーし、コントローラーとテンプレートを重ねます。
6 件の GET で元の Rails、生成した Go、復元した Rails のステータス、メディア型、JSON、DB の内容を確認します。
キーの変更とレコードがない場合も含みます。JSON は読み取った値を比較し、キーの順序や空白は比較しません。
[記録の比較](demo.ja.md)には `--equiv` を追加します。

[Equivalence](https://github.com/s4na/equivalence) の `equiv` を使うと、
どの列から JSON を作るかと、元の入力から Go のハンドラーを再生成できるかも確認できます。
下の例は通常の Rails のディレクトリ構成を使います。自分で用意した信頼できる実行ファイルを使ってください。

```sh
work=$(mktemp -d)
mkdir "$work/input"
cp -R demo/rails/. "$work/input/"
cp -R demo/view_app/. "$work/input/"
go build -o "$work/shifter" ./cmd/shifter
equiv trace-rails --root "$work/input" \
  --endpoint 'GET /halls/:hall/lamps' --endpoint 'GET /lamps/:id' \
  --json "$work/paths.json"
"$work/shifter" app to-go "$work/input" "$work/go"
equiv inspect-shifter --root "$work/go" --source "$work/input" \
  --shifter "$work/shifter" --ruby "$(ruby -rrbconfig -e 'print RbConfig.ruby')" \
  --json "$work/bindings.json"
```

一覧と詳細の 2 件で `traced`、生成した Go で `candidates 2` と表示されます。
`paths.json` で `power` が `watts` に由来すること、
`bindings.json` で `reproduced_from_source` が `true` であることを確認します。
どちらも静的な確認です。応答や DB の内容を比べるには上のデモを実行してください。

## Rails 標準のヘルスチェックを確認する

`rails/health#show` に向けた固定パスの GET は、レポートに `rails_health` として表示されます。
省略可能な拡張子と `format: false` に対応します。ルートの既定値には `format` の `html` と `json` だけを指定できます。
Rails が提供するアクションなので、Shifter は `Gemfile.lock` で `railties` と `actionpack` が同じ版かを確認します。
動作を確認したのは RubyGems の Rails 8.1.4.1 です。[Rails 8.2.0.alpha の 2 リビジョン](../internal/app/railsinput/health.go)も入力として受け付けますが、こちらはソースの確認に限ります。
古い 8.1 系では `Vary` ヘッダーが異なることがあります。

Rails 8.1.4.1 を用意し、リポジトリ直下で次を実行します。

```sh
go test -count=1 -run '^TestRailsHealthRoundTrip$' ./internal/app
```

`ok` と表示されれば成功です。テストは時刻を固定し、検証用の Rails アプリ、生成した Go サーバー、復元した Rails アプリで 14 件のステータス、本文、`Content-Type`、`Vary` を比較します。
さらに Go が未対応の 5 件に **501** を返すことを確認します。

- 本文のない GET または HEAD を送ります。拡張子、ルートの既定値、クエリの単一の `format`、`Accept` の順で応答の形式を決めます。
  `Accept` が未指定か、`*/*` または `text/html` なら緑色の HTML を返します。
  `application/json` なら、`status` が `up` で UTC の時刻を秒単位で含む JSON を返します。
  HEAD では本文を省きます。`Accept: text/plain` の場合、標準のエラー応答では **406** になります。
- `Accept` で形式を決める際、複数の形式や優先度の指定、`X-Requested-With` があると Go は **501** を返します。
  未対応の形式も拒否します。復元先は Rails を直接呼ぶため、応答が異なる場合があります。
- 標準設定で起動済みのアプリが対象です。Shifter は `app`、`config`、`lib` 以下の Ruby ファイルと `Gemfile`、`config.ru` を読み、コントローラー、応答形式、タイムゾーンの変更を示す記述を探します。
  実行時の変更、ミドルウェア、認可、条件付きリクエストは別途確認してください。
  起動失敗や例外時に Rails が返す **500** は Go で再現しません。DB や外部サービスの稼働状況も調べません。

## レコードを作成・更新・削除する

[書き込みのデモ](../demo/writes/app/controllers/bulbs_controller.rb)には 6 つのルートがあります。
[SQLite ドライバー](../demo/README.ja.md)を用意し、リポジトリのルートで次を実行します。

```sh
go run ./cmd/shifter app to-go demo/writes
ruby demo/changes.rb
```

生成した両方のサーバーは、既定で書き込みを **503** で拒否します。
デモはこの動作を確認した後、使い捨ての DB で書き込みを有効にします。
元の Rails アプリ、生成した Go サーバー、復元した Rails API でそれぞれ 22 件を順に実行します。
ラベルの重複や必須項目の欠落で失敗したときも、毎回別の接続から保存された行を読み直します。
フレームワークの例外ではステータスと行を比較し、それ以外では Content-Type と JSON の値または空の本文も確認します。
[Equivalence](demo.ja.md#各段階を-2-つずつ比べる) では HTTP と SQLite の両方を必須にして 3 組を比較できます。

```sh
ruby demo/changes.rb --equiv
```

生成コード、スキーマ、制約、アクセス制御を先に確認してください。
書き込みを有効にするには、サーバーの環境に `SHIFTER_WRITE=1` を設定し、`SHIFTER_DB` に既存の隔離したコピーを指定します。
Go に組み込む場合は、外部キー制約を有効にした SQLite 接続を `HandlerWithWrites(db)` に渡します。
`Handler(db)` は常に書き込みを拒否します。書き込み 1 回につき 1 つのトランザクションを使います。

- API コントローラーと、整数の主キー `id` を持つ単純なモデルが対象です。
  `create!` と、`find(params[:id])` で取得したレコードの `update!`、`destroy!`、`destroy` を扱います。
  作成と更新ではレコードの JSON または `head :no_content`、削除では後者のみを返せます。
- ルートキーを明示した 1 MiB 以下の JSON オブジェクトを、クエリ文字列なしで送ります。
  アクション内か private メソッドで [Strong Parameters](parameters.ja.md) の `require` と `permit`、または `expect` を使います。
  主キーを除くスカラー列だけを許可し、列の型に合う値を指定してください。
  暗黙の型変換、自動ラップ、不正な入力、既定値、エラー本文の挙動は異なることがあります。
- 必須の文字列にはモデルで `validates :label, presence: true` を指定します。
  作成では `new` の後で `if record.save`、更新では ID で検索してから `if record.update(attributes)` で分岐します。
  成功時はレコードの JSON を作成なら 201、更新なら 200 で返します。
  失敗時は `else` で同じレコードの `errors` を JSON と 422 で返します。
  必須の列はレポートの `write.required_strings` で確認できます。
  更新時に省略した項目は、同じトランザクションで保存済みの値を読み取って検査します。
  正しい形式の JSON オブジェクトなら、行がない場合の 404 がパラメーターエラーより優先されます。
  値が空なら行を変更しません。デモでは null、空文字、項目の省略、空白だけの文字列を試します。
  エラーメッセージは標準の英語を使い、作成時の必須列には既定値を指定しません。
  独自メッセージと条件付きの検証には対応していません。
- その他のモデルのバリデーション、自動タイムスタンプ、コールバック、楽観ロック、スコープを通した取得、テナントのチェック、複数の書き込みにまたがるトランザクションは未対応です。
  トリガーと連鎖削除の影響も別途確認してください。

## Go から Rails の API を生成する

上で用意したサンプル DB と同じシェルを使います。起動には Rackup と Puma を使います。Bundler は不足している gem をダウンロードします。

```sh
"$out/shifter" app to-rails demo/go
"$out/shifter" app to-rails demo/go "$out/api"
(cd "$out/api" && bundle install && SHIFTER_DB="$out/sample.db" bundle exec rackup -s puma -o 127.0.0.1 -p 3000)
```

Go サーバーを停止してから起動してください。先ほどと同じ3つのリクエストを試せます。確認が済んだら Ctrl+C で終了します。生成した `app/controllers/shifted_controller.rb` の各アクションが SQLite を読み取り専用で開き、パスから受け取った値をバインドします。

- 標準の `net/http` に直接登録した1パッケージ内のハンドラーが対象です。固定テキスト、空の応答、JSON、`database/sql` の1件検索と一覧取得、単純な JSON 応答ヘルパーに対応します。
  本文が 0 バイトの場合、指定したメディア型を保ち、未指定なら生成した両サーバーでも付けません。
  204 と 304 では Rack が `Content-Type` を許さないため、指定があれば要確認とします。
- `Scan` の順番と JSON タグを照合し、文字列、64 ビット整数、真偽値、浮動小数点数とそのポインターを扱います。対象列は SQLite で対応する型の値を格納していると仮定します。型変換の境界値、独自のシリアライズや JSON のキー順、他の DB ドライバーの挙動までは再現しません。
- `main` がログ設定、`os.Getenv` での設定取得、テンプレートの読み込みを行ってから
  `http.ListenAndServe(address, nil)` を直接呼ぶ場合でも、`http.HandleFunc` に渡す
  独立した名前付き関数は部分変換できます。全ハンドラーを移せても初期化は要確認と記録します。
  テンプレートなどの状態を取り込んで作るハンドラーは未実装のままです。
- ミドルウェア、不明な関数呼び出し、追加のヘッダーは対象外です。部分変換も `app --partial to-rails` で明示します。ルーターを外から包む処理や別パッケージの初期化は検査できません。

## Go の構造体を JSON で返す

無名の構造体の全項目に値を入れて、`json.NewEncoder(w).Encode` に渡します。
項目はすべて公開し、文字列、整数、真偽値の定数を使います。文字列の項目を 1 つだけ
`time.Now().UTC().Format(time.RFC3339)` で指定できます。生成した両サーバーは
リクエストごとに時刻を取得します。レポートの `json_object` には宣言順に項目が並び、
時刻を入れる項目には `utc: true` が付きます。

JSON の項目名には半角英数字、アンダースコア、ピリオド、ハイフンを使います。
`-` での項目の除外、名前の重複、タグのオプション、埋め込みフィールド、
名前付きの構造体は手で確認してください。ハンドラー全体を変換するには、
独自の形式選択など、応答前の処理も対応範囲に収まる必要があります。

[開発環境](development.ja.md)を用意し、リポジトリのルートで
[実行例](../internal/app/json_object_test.go)を試します。

```sh
go test -count=1 -run '^TestGoJSONObjectRoundTrip$' ./internal/app
```

`ok` と表示されれば成功です。テストは時刻を固定し、元の Go、生成した Rails、復元した Go で
2 件のリクエストのステータス、メディア型、本文のバイト列を比較します。

## 同じローカル関数を Go の複数の経路に登録する

関数リテラルを `:=` でローカル変数に代入し、1 つ以上の経路でその変数を
`HandleFunc` に直接渡せます。各パターンに HTTP メソッドを指定してください。
関数を直接書いた場合と同じように、ハンドラー全体を検査します。

変数は登録処理の中だけで使います。再代入、別の変数への代入、アドレスの取得、
ラッパーへの受け渡しがある場合、その関数内の登録は手で確認してください。

リポジトリのルートで[実行例](../internal/app/local_handler_test.go)を試します。

```sh
go test -count=1 -run '^TestLocalHandlerRoundTrip$' ./internal/app
```

テストが通ります。同じハンドラーを使う 2 経路を含む 4 件のリクエストで、
元の Go、変換した Rails、復元後の Go の応答を比較します。

## パスの数値から JSON 応答を計算する

[開発環境](development.ja.md)を準備し、[メーターの例](../internal/app/calculation_test.go)を実行します。
待ち受けポートを開かずに 13 件のリクエストを試します。

```sh
go test ./internal/app -run '^TestArithmeticRoundTrip$' -count=1
```

`ok` と表示されれば成功です。元の Go、生成した Rails、復元した Go のステータス、ヘッダー、本文を比べます。
入力が範囲を超える例と、計算で符号付き整数があふれた後に比較する例を含みます。

GET のハンドラーで `r.PathValue` を 1 つ読み、`strconv.ParseInt` で 10 進数として解釈します。
ビット幅には 8、16、32、64 のいずれかを指定します。直後にエラーを調べ、失敗したら
エラーまたはステータスを返して処理を終了します。成功したら、文字列をキー、整数か真偽値を値とする
マップを JSON にします。どの項目にも入力の数値を使います。この数値だけを `int64` の引数として
受け取り、式を 1 つ返す補助関数も使えます。

- 足し算、引き算、掛け算と、最後に 1 回の比較ができます。Ruby でも演算のたびに 64 ビットで折り返します。
- キーは半角英数字と `.`、`_`、`-` を使い、最大 32 項目まで指定できます。各式は数値や変数と演算子を合わせて 63 個までです。
- 入力のビット幅や演算子を変えると、[Equivalence のレポート](https://github.com/s4na/equivalence/blob/main/docs/shifter.ja.md)に差が出ます。
  計画の比較だけでは、応答が同じかどうかは分かりません。

## Go で検索前にパスの数値を確認する

[Go のハンドラー](../internal/app/testdata/typed/app.go)で、パスの数値を 2 つ確認し、逆順で検索に使う例です。
テストは一時的な SQLite ファイルを使い、ポートを開かずに Rails にリクエストを送ります。

```sh
go run ./cmd/shifter app to-rails internal/app/testdata/typed
go test -count=1 -run '^TestGoPathChecksRunBeforeTheQuery$' ./internal/app
```

処理が 1 件、要確認が 0 件で、テストが通ります。レポートの `path_checks` は入力を確認する順、
`args` は SQL に値を渡す順です。整数に変換した値は `go_int64` と表示されます。
この例ではエリアが不正なら 400、ID が不正なら 422 を返します。最初のエラーで処理を止め、検索は実行しません。

- ハンドラーの先頭で `id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)` のように宣言します。
  複数のパス要素を扱う場合も、名前ごとに 1 回ずつ確認します。
  各宣言の直後に `if err != nil` が必要です。分岐内では固定の `http.Error`、`http.NotFound`
  またはエラーステータスのいずれかを返し、`return` で終了します。
- 変換した数値はすべて、後に続く 1 件検索または一覧取得で使います。
  同じパスの元の文字列を別の SQL 引数に使うこともできます。
  10 進数以外の変換、エラーの無視、独自の判定、途中に別の処理がある場合は手で確認します。
  部分変換では[パスの読み取り関数](path-inputs.ja.md)も使えます。
- ステータス、メディア型、本文を比べてください。Rails は JSON の応答に
  `X-Content-Type-Options: nosniff` など既定のヘッダーを追加することがあります。

## Go の SQLite 書き込みを移す

[デモの準備](../demo/README.ja.md)を済ませ、リポジトリのルートで実行します。
[元の Go API](../demo/go/commands/app.go) には 6 つのハンドラーがあります。
デモは毎回新しい DB を用意します。ネットワークでの待ち受けは行いません。

```sh
go run ./cmd/shifter app to-rails demo/go/commands
ruby demo/commands.rb
```

処理が 6 件、要確認が 0 件と表示されます。元の Go API、生成した Rails アプリ、復元した Go サーバーで
それぞれ 25 件のリクエストを順に実行し、毎回ステータス、メディア型、本文、確定した行を確認します。
Equivalence が使える環境では、3 段階の結果を 2 つずつ総当たりで比較できます。

```sh
ruby demo/commands.rb --equiv
```

- 生成した両サーバーは既定で書き込みを **503** で拒否します。
  隔離した DB のコピーを `SHIFTER_DB` に指定し、`SHIFTER_WRITE=1` で有効にします。
  復元した Go ルーターを組み込むときは外部キーを有効にした `HandlerWithWrites(db)` を使い、
  ルーターの外側で権限を確認します。
- POST、PUT、PATCH、DELETE の直接登録が対象です。`*sql.DB` の `Exec` または
  `ExecContext(r.Context(), ...)` で、[対応する SQL](mutations.ja.md) にパスの値（`r.PathValue`）や JSON の各項目を渡します。
  SQLite が 1 文を確定します。Rails では `config/commands.rb` の Rack ハンドラーを使います。
- `err != nil` の場合は、固定の `http.Error`、`http.NotFound` またはエラーステータスを返し、
  return で処理を終えます。`RowsAffected()` が 0 の場合に別の応答を返すこともできます。
  この判定がなければ該当行がなくても成功します。最後は 2xx の `WriteHeader` を呼びます。
- JSON の本文は、`var` で宣言した初期値のない構造体に `json.NewDecoder(r.Body)` で読み込みます。
  デコーダーを変数に入れて `DisallowUnknownFields()` を呼ぶこともできます。
  `if` の初期化文で読み込み、エラーがあれば書き込む前に return してください。
  64 ビット環境で、公開フィールドの型は `string`、`bool`、`int`、`int64` またはそのポインターにします。
  項目がない場合と null の場合は型のゼロ値を使い、ポインターなら SQL の NULL を渡します。
  単純な JSON タグと `omitempty` に対応します。独自のデコーダー、入れ子のフィールド、追加の検証処理は対象外です。
- キーが重複しない UTF-8 の JSON オブジェクトを 1 つだけ、1 MiB 以内で送ります。
  元のデコーダーが受け付ける場合でも、生成先では上限を超えた本文や複数の値を拒否します。
  Ruby では json gem の 3.3.2 以上、4 未満を使います。キーの重複、壊れた入力、深く入れ子になった未知の項目、
  本文を先に読むミドルウェアがあると、結果が変わる場合があります。
- 採番された ID の取得、追加の副作用、明示的なトランザクションは対象外です。
  トリガー、外部キー、同時実行時の動作は別途確認してください。
  経路の選択やエスケープしたパスの扱いが Go と Rails で異なる場合があります。

## 生成したアプリを元の言語に戻す

両方の変換で同じ版の Shifter と新しい出力先を使います。

```sh
work=$(mktemp -d)
go build -o "$work/shifter" ./cmd/shifter
"$work/shifter" app to-go demo/rails "$work/go"
"$work/shifter" app to-rails "$work/go" "$work/back-in-rails"
"$work/shifter" app to-rails demo/go "$work/rails"
"$work/shifter" app to-go "$work/rails" "$work/back-in-go"
```

Shifter は版を記録した `shifter.json` から全ファイルを再生成し、入力ディレクトリとバイト単位で照合します。
ファイルの追加（`Gemfile.lock` など）、欠落、編集、シンボリックリンクがあれば停止します。
ビルドや編集の前に、変換直後の状態を別に保管してください。
レポートとダイジェストで確認できるのは整合性までです。実行前にファイルの出どころを確認してください。
戻したコードは対応範囲の処理を新しく書き直したものです。コメント、元のディレクトリ構成、独自の変更は復元しません。

[両方向のデモ](../demo/README.ja.md) で 3 段階の結果を確認できます。
