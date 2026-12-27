# Rails の関連先を Go で読み取る

[English](associations.md) · **日本語** · [ガイド一覧](README.ja.md)

`shifter associations to-go` は `app/models` と `db/schema.rb` を読み、保存済みの行のキーを使って関連先を取得する SQLite の検索処理を生成します。
変換中にアプリを起動したり、DB に接続したりすることはありません。

## 本棚の例を試す

[実行環境](development.ja.md)を用意し、リポジトリのルートで次のコマンドを実行します。
最初の変換では `Shelf#books` と `Book#shelf` の 2 件がレポートに表示されます。
2 回目は新しいディレクトリに `associations.go` と `associations.json` を生成します。

```sh
out=$(mktemp -d)
mkdir -p "$out/api/db" "$out/api/app/models"
cat > "$out/api/db/schema.rb" <<'RUBY'
ActiveRecord::Schema.define do
  create_table "shelves" do |t|
    t.string "code"
  end
  create_table "books" do |t|
    t.integer "shelf_id"
    t.boolean "listed"
    t.string "title"
  end
end
RUBY
cat > "$out/api/app/models/library.rb" <<'RUBY'
class Shelf < ActiveRecord::Base
  has_many :books, -> { where(listed: true).order(title: :asc) }
end

class Book < ActiveRecord::Base
  belongs_to :shelf, optional: true
end
RUBY
go run ./cmd/shifter associations to-go "$out/api"
go run ./cmd/shifter associations to-go "$out/api" "$out/reads"
go build "$out/reads/associations.go"
go test -count=1 ./internal/associations
```

コードを生成する前に、レポートの宣言位置、`owner_table`、`owner_key`、`target_table`、`target_key`、`key_type`、SQL を確認します。
`omitted` は、`dependent` や `touch` など、読み取りに使わなかったオプションの一覧です。
スキーマや関連の宣言に未対応の箇所があると、通常は生成を中止します。
内容を確認し、対応する読み取りだけを生成するときは `associations --partial to-go` を使います。
レポートと生成物は非公開で保管してください。

## 関連先の行を取得する

読み取り専用の SQLite 接続を使います。呼び出し側で、関連元と関連先のどちらにもアクセスできることを確認してください。
関連名はコードで決め、アクセスを許可した行の `owner_key` に保存されている値を渡します。
`Shelf#books` の場合は、本棚の `id` を渡します。検索処理では `listed` が真の本をタイトル順に取得します。

```go
rows, err := associations.Lookup(ctx, db, "Shelf#books", int64(7))
if err != nil {
    return err
}
defer rows.Close()
for rows.Next() {
    var id, shelfID int64
    var listed bool
    var title sql.NullString
    if err := rows.Scan(&id, &shelfID, &listed, &title); err != nil {
        return err
    }
    // Use the selected book here.
}
return rows.Err()
```

`Lookup` は `*sql.DB`、`*sql.Conn`、`*sql.Tx` を受け取り、DB の列順で `*sql.Rows` を返します。
`Book#shelf` には本の `shelf_id` を渡します。キーが `nil` なら該当する行はありません。
整数、文字列、バイナリのキーにはそれぞれ符号付き整数、文字列、バイト列を使います。UUID にはバイト列を渡します。
保存値の読み取りと変換には DB ドライバーを使います。

## 対応する宣言

- `belongs_to` と `has_one` は最大 1 行、`has_many` は複数行を取得します。
  キーは[スキーマ](records.ja.md)と照合します。リテラルで指定した `class_name`、`foreign_key`、`primary_key` を扱います。
  逆方向の `belongs_to` が直接宣言されている場合は、そこから外部キーを特定できます。単複形などは Rails の標準設定を想定します。
- `ActiveRecord::Base` または抽象クラスの `ApplicationRecord` を継承したモデル内に直接書いた宣言が対象です。
  `ActiveSupport::Concern` の `included` ブロックに書いた宣言も、取り込むモデルを 1 つに特定できれば扱えます。
- 引数のないラムダ内では、固定のハッシュを指定した `where` や `where.not`、シンボルや並び順のハッシュを指定した `order`、正の件数を指定した `limit` を組み合わせられます。
  並び順を指定しないと、条件に合うどの行を SQLite が選ぶかは決まりません。
- 多相関連、中間テーブル、`through`、動的な条件、検出した既定スコープ、型の合わないキーには対応していません。
  初期化処理や gem、実行中のメソッド定義による変更をすべて検出できるわけではありません。
- 生成したコードが読むのは保存された列の値です。モデルのインスタンス、コールバック、関連のキャッシュ、独自のシリアライズ、認可、宣言の外でのテナント制限、検証や書き込みは再現しません。
  利用前に別途確認してください。[公開アプリで確認した範囲](../EVALUATIONS.md)も参照してください。
