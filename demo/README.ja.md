# 照明のデモを試す

[English](README.md) · **日本語** · [ガイド一覧](../docs/README.ja.md)

Go と Rails で同じ部屋の照明を探すと、結果は同じでしょうか。
このデモではルート、レコード、検索処理を両方向に移します。
移行先の HTTP ハンドラーは手書きです。ハンドラーの生成も試すには[アプリの変換](../docs/applications.ja.md)を参照してください。

## 準備する

[実行環境](../docs/development.ja.md)に加えて、cgo と C コンパイラーが必要です。
[デモ専用のモジュール](go/go.mod)で使う SQLite ドライバーが手元にない場合は、リポジトリのルートで次のコマンドを実行して取得します。

```sh
(cd demo/go && go mod download github.com/mattn/go-sqlite3)
```

## 検証する

リポジトリのルートで次を実行します。準備が済んでいればオフラインで試せます。
HTTP サーバーは起動しません。

```sh
ruby demo/check.rb
```

成功すると末尾に `6 GET cases passed in each direction` と表示され、終了コードは **0** になります。
生成したソース、SQLite ファイル、応答は終了時に一時ディレクトリから削除されます。
サーバーを止める操作は不要です。

[6 件のリクエストと、Equivalence で保存内容を比べる方法](../docs/demo.ja.md)も確認できます。
