# SQLite の検索処理を移す

[English](queries.md) · **日本語** · [ガイド一覧](README.ja.md)

`queries` は検索処理を 1 つずつ移します。
Rails のスコープからは Go の `database/sql` 用コードを、Go の定数の SELECT からは Active Record の接続で実行できる Ruby コードを生成します。
対象のアプリや SQL を変換時に実行しません。

## 変換前に確認する

[実行環境](development.ja.md)を用意します。
Rails は `app/models` のあるルート、Go は SQL を呼ぶパッケージのディレクトリを指定します。

```sh
out=$(mktemp -d)
mkdir -p "$out/shop/app/models" "$out/storage"
cat > "$out/shop/app/models/shelf.rb" <<'RUBY'
class Shelf < ActiveRecord::Base
  scope :available, ->(area) { where(area: area).order(:id) }
end
RUBY
cat > "$out/storage/find.go" <<'GO'
package storage
import "database/sql"
func Lookup(db *sql.DB, id int64) (string, error) {
    var area string
    err := db.QueryRow("SELECT area FROM shelves WHERE id = ?", id).Scan(&area)
    return area, err
}
GO
go run ./cmd/shifter queries to-go "$out/shop"
go run ./cmd/shifter queries to-rails "$out/storage"
```

どちらも検索式が 1 件表示されます。
`queries` には関数名やスコープ名から付けた識別名、元のファイルと行、SQL、バインド順の引数名、単一行を返すかが入ります。
SQL の定数や業務上の名前を含むので公開しないでください。
`issues` に未対応箇所がある場合は生成を中止します。
確認後に対応分だけ移すには `queries --partial to-go` などと指定します。

## 移行先で呼び出す

```sh
go run ./cmd/shifter queries to-go "$out/shop" "$out/queries"
go run ./cmd/shifter queries to-rails "$out/storage" "$out/rails"
go build -o "$out/queries.a" "$out/queries/queries.go"
ruby -c "$out/rails/shifted_queries.rb"
go test -count=1 ./internal/queries
```

アプリの認証、テナント制限、呼び出し元が追加する条件、トランザクション、引数の計算、取得後の加工は含まれません。
信頼できる入力で元の条件と生成結果をレビューし、権限を制限した読み取り専用の SQLite 接続で検証してください。
クエリ名はアプリ側で固定し、リクエストで自由に選べるようにしないでください。

- Go では `queries.Run(ctx, db, "shelf_available", map[string]any{"area": "west"})` を呼びます。
  `db` は `*sql.DB` や `*sql.Tx` です。
  戻り値は `*sql.Rows` とエラーです。
  DB 上の表現に合わせた非 NULL のスカラー値を指定してください。
  同じ引数名が複数回現れたら、同じ値を繰り返しバインドします。
  呼び出し側で行の列順と型を確認し、読み取り後に `rows.Err()` と `rows.Close()` を確認します。
- Ruby では `shifted_queries.rb` を読み込み、`ShiftedQueries.fetch("Lookup", 12)` を呼びます。
  `QueryRow` では元の検索を `LIMIT 1` の付いた外側の SELECT で包み、先頭行の値の配列を返します。
  該当なしなら `nil` です。
  `Query` では全行を配列で返します。
  Go の呼び出しに渡していた値を同じ順で渡してください。
  式や定数の値も引数として指定します。
  同じ関数に複数のクエリがある場合は識別名に連番が付きます。

## Rails で扱える検索

- Rails は標準の英語のテーブル名を使うトップレベルのモデルが対象です。
  `ActiveRecord::Base` の直下か、同クラスを継承した抽象クラス `ApplicationRecord` の直下であることを確認します。
  親クラスを `app/models` で確認できない場合や、モデルや継承元に `ignored_columns`、`only_columns` など取得する列の指定がある場合は除外します。
- スコープのラムダ内で `where`、`where.not`、`order` をつないだ単純な式を扱います。
- ハッシュ形式の条件に整数、文字列、真偽値を直接書いた場合、`db/schema.rb` で列の型との一致を確認できるものだけ変換します。
  異なる型への暗黙の変換は再現しません。
  モデルや継承元が `normalizes` で正規化する列を参照するハッシュ条件は除外します。
  並び順だけを指定する場合は保存済みの値を使えます。
- 関連、結合、動的な条件、独自の型変換、配列の展開、暗黙の絞り込みには対応しません。独自のモジュールや設定で追加される条件は検出できない場合があります。

## Go で扱える検索

Go は `Query`、`QueryRow` とそれぞれの `Context` 版の呼び出しを名前で探します。
パッケージ内の定数を解決し、匿名の `?` を使う単一の SELECT を扱います。
動的な組み立て、可変長引数の展開、複文、コメント、未対応の関数は除きます。
SQL の妥当性や呼び出し先の型、実行経路は保証しません。

[公開アプリの検索式で検証した範囲](../EVALUATIONS.md)を確認してください。
