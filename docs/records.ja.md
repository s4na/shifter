# 既存の SQLite データを移行先の言語で読む

[English](records.md) · **日本語** · [ガイド一覧](README.ja.md)

`records` は、Rails のスキーマから Go の構造体と主キー検索を、Go アプリなどが使う SQLite のテーブル定義から Active Record モデルを生成します。
変換時に DB を開いたり、入力の SQL や Ruby を実行したりしません。

スキーマには通常のファイルを指定します。シンボリックリンクは使えません。

## 小さい例を試す

[実行環境](development.ja.md)を用意します。
Rails の定義の解析には Go と Ruby の Prism を使います。
SQLite の定義の解析には Active Record も必要です。
インストールしたバージョンの予約名（`save` など）と列名が衝突する表は除外します。
生成したモデルのテストには sqlite3 を使います。

```sh
out=$(mktemp -d)
cat > "$out/schema.rb" <<'RUBY'
ActiveRecord::Schema.define do
  create_table "trays" do |t|
    t.string "label", null: false
    t.integer "capacity"
  end
end
RUBY
echo 'CREATE TABLE trays (id INTEGER PRIMARY KEY, label TEXT NOT NULL, capacity INTEGER);' > "$out/schema.sql"
go run ./cmd/shifter records to-go "$out/schema.rb" "$out/records"
go run ./cmd/shifter records to-rails "$out/schema.sql" "$out/models"
go build -o "$out/records.a" "$out/records/records.go"
ruby -c "$out/models/shifted_records.rb"
go test -count=1 ./internal/records
```

両方向で 1 表分のソースと `records.json` ができます。
既存のアプリでは、最終状態を表すスキーマファイルを指定してください。
出力先を省くと、対象の表、主キー、列、型、NULL の可否、未対応箇所を JSON で確認できます。
Rails の列を定義するときに `default:` を指定していれば、`defaults` にその列名が入ります。
既定値は記録しません。値を求める式も実行しません。
未対応の宣言がある場合は生成を中止します。
内容を確認し、一部の表だけでよければ `records --partial to-go` や `records --partial to-rails` を使えます。
入力も出力も公開しないでください。

## Go で主キーを使う

Go では生成したパッケージの `records.FindTrays(ctx, db, 12)` が `records.TraysRow` とエラーを返します。
`db` にはアプリで使用中の SQLite ドライバーの `*sql.DB`、`*sql.Conn`、`*sql.Tx` を渡します。
キーはプレースホルダーを通じて渡し、行がない場合は `sql.ErrNoRows` を返します。
NULL を許す列にはポインターを使います。
日付と日時は保存された文字列、JSON とバイナリ形式の UUID はバイト列で受け取ります。
独自の型変換は移植しません。

## Rails で主キーを使う

Rails では生成ファイルを読み込み、既存の接続で `ShiftedRecords::TraysRow.find(12)` を呼びます。
テーブル名と主キーを明示し、単一テーブル継承を無効化しています。
取得したレコードは `readonly?` が真になります。
クラス経由の一括更新などは防げないので、必ず読み取り専用の DB 接続を使ってください。
SQLite 接続の journal_mode は既存ファイルと合わせてください。

## 対応範囲

どちらの方向でもアクセス制御とテナントの絞り込みは呼び出し元が担当します。
モデルの関連、既定スコープ、コールバック、マイグレーション、書き込み、データの移送は含みません。
複合主キー、主キーのない表、仮想表、型が不明な列は対象外です。
SQLite 以外の方言には対応していません。
[公開アプリでの測定範囲](../EVALUATIONS.md)も参照してください。
