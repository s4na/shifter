# Go の SQLite 書き込みを Rails に移す

[English](mutations.md) · **日本語** · [ガイド一覧](README.ja.md)

`shifter mutations to-rails` は、Go の1パッケージから `Exec` と `ExecContext` を探します。出力先を省略すると、変換できる SQL と要確認の箇所を JSON で表示します。出力先を指定しても、変換時にはアプリと SQL を実行せず、DB に接続しません。

生成した Ruby は、呼び出しごとに `allow_write: true` を指定し、Active Record と SQLite の両方でトランザクションが開いているときに書き込みます。実行前に SQL と引数の順番をレビューし、検証には本番から隔離した SQLite ファイルと合成データを使ってください。

## 変換前に確認する

[開発ガイド](development.ja.md)の環境を用意して、リポジトリのルートで実行します。

```sh
out=$(mktemp -d)
mkdir "$out/storage"
cat > "$out/storage/write.go" <<'GO'
package storage

import "database/sql"

func Rename(tx *sql.Tx, label string, bin, id int64) (sql.Result, error) {
    const sql = "UPDATE trays SET label = ? WHERE bin = ? AND id = ?"
    return tx.Exec(sql, label, bin, id)
}
GO
go run ./cmd/shifter mutations to-rails "$out/storage"
```

この例では `mutations` に `Rename` が1件、`args` に `label`、`bin`、`id` が順に表示されます。識別名には Go の関数名を使い、重複するときは `_2` などの連番を付けます。再生成したら元のファイル、行、SQL と識別名の対応を見直してください。検査結果や生成物には業務上の名前や SQL の定数が含まれるので、公開しないでください。

`issues` に未対応箇所があると、通常は生成を中止します。内容を確認し、対応した文だけを移す場合は `mutations --partial to-rails` を使います。元の処理に必要な文が欠けている場合は、呼び出す前に補ってください。

## 生成したコードでロールバックを確認する

出力先には存在しないディレクトリを指定します。`mutations.json` に検査結果、`shifted_mutations.rb` にアダプターが入ります。

```sh
go run ./cmd/shifter mutations to-rails "$out/storage" "$out/rails"
ruby -c "$out/rails/shifted_mutations.rb"
ruby -r "$out/rails/shifted_mutations.rb" - <<'RUBY'
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
db = ActiveRecord::Base.connection
db.execute("CREATE TABLE trays (id INTEGER PRIMARY KEY, bin INTEGER, label TEXT)")
db.execute("INSERT INTO trays VALUES (1, 2, 'ink')")
db.transaction do
  count = ShiftedMutations.apply("Rename", "paper", 2, 1, allow_write: true)
  raise "unexpected count" unless count == 1
  raise "update failed" unless db.select_value("SELECT label FROM trays") == "paper"
  raise ActiveRecord::Rollback
end
raise "rollback failed" unless db.select_value("SELECT label FROM trays") == "ink"
puts "rollback OK"
RUBY
go test -count=1 ./internal/mutations
go test -count=1 -run '^TestMutationConversion$' ./cmd/shifter
```

`apply` は SQLite が返した変更件数を返します。条件が主キーと一致することは確認しません。複数行が対象になる場合もあります。呼び出し側で件数を確認し、想定と異なれば例外を送出してトランザクション全体をロールバックしてください。DB の例外はトランザクションの外で処理します。

## 変換できる文

- 実行環境のビルド対象になる Go ファイルを読みます。テストファイルは除きます。検査はメソッド名に基づくため、呼び出し先の型、実行経路、独自のラッパーは確認しません。
- パッケージ内の定数で決まる単一の SQL を扱います。列名と表名は引用符のない英数字とアンダースコアに限り、数字始まりと一部の予約語は除きます。
- `INSERT INTO` は列名が明示された1行分の `VALUES` に対応します。`UPDATE` は `列 = 値` の代入を扱います。値には匿名の `?`、非負の10進整数、単一引用符の文字列、`NULL` を使えます。文ごとに1つ以上の `?` が必要です。
- `UPDATE` と `DELETE FROM` では、`WHERE` に少なくとも1つの `列 = ?` が必要です。条件は `AND` でつなぐことができ、追加の比較には `=`、`<`、`<=`、`>`、`>=` を使えます。
- 動的な SQL、可変長引数の展開、名前や番号の付いたパラメーター、コメント、複文、副問い合わせ、関数呼び出し、`OR`、`RETURNING` には対応しません。

## 呼び出し元で用意するもの

- SQLite ファイルとそのディレクトリへの権限を必要な範囲に制限します。`allow_write` は呼び出し側で明示します。リクエストから実行する文や許可の有無を選べるようにしないでください。
- 認証、認可、テナント制限、値の計算、トランザクション境界、実行順、例外処理、ジョブは移しません。Active Record の接続で SQL を実行するため、モデルの検証やコールバックも動きません。DB の制約、トリガー、連鎖削除の影響を別途確認してください。
- `args` の順に、Go で渡していた値を渡します。式と定数も引数に含まれます。`ExecContext` のコンテキストは移しません。使える値は符号付き64ビット整数、有限の浮動小数点数、真偽値、UTF-8 または US-ASCII の文字列、バイナリ文字列、`nil` です。バイナリには `.b` を使います。
- `LastInsertId` や変更した行自体は返しません。[公開アプリで確認した範囲](../EVALUATIONS.md) も参照してください。
