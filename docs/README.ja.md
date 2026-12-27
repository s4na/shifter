# Shifter のガイド

[English](README.md) · **日本語** · [プロジェクトの概要](../README.ja.md)

コマンドはリポジトリのルートで実行してください。
Go と Ruby があれば、[最初の計算](../README.ja.md#まず試してみる)から試せます。

## 目的から探す

| やりたいこと | ガイド |
| --- | --- |
| 環境を用意し、テストを一通り実行する | [開発とテスト](development.ja.md) |
| 依存関係とモジュールの大きさを調べる | [モジュールの責務と依存関係](modules.ja.md) |
| 計算を書き直して元の言語に戻す | [Go と Ruby の関数](functions.ja.md) |
| 条件の境界で応答を比べる | [GET API と Equivalence](http.ja.md) |
| Go や Rails のサーバーを生成する | [アプリの変換](applications.ja.md) |
| Rails API の全経路を Go に移す | [Rails API の自動変換](native.ja.md) |
| Go の HTTP API を Rails に移す | [Go の API の自動変換](native-rails.ja.md) |
| Rails のアクション内の判定順を保つ | [Rails のアクションを Go に移す](rails-flows.ja.md) |
| Go のフックで Rails の入力を読む | [パス変数と JSON のフィルター](rails-inputs.ja.md) |
| サーバーとライブラリをまとめて生成する | [アプリの部分移植](projects.ja.md) |
| 自分で書いた HTTP ハンドラーをつなぐ | [ルート](routes.ja.md) |
| 固定の応答を Go や Rack で再利用する | [HTTP の応答](responses.ja.md) |
| Go の分岐を残して未移植の処理を補う | [ハンドラーの分岐](flows.ja.md) |
| JSON の出力を組み立てる | [Jbuilder のビュー](views.ja.md) |
| パスの値を後続の処理に渡す | [Go のパス入力](path-inputs.ja.md) |
| ハンドラーからデータベースの呼び出しをたどる | [Go のハンドラーと SQL](sql-links.ja.md) |
| JSON の入力項目を絞り込む | [Rails の入力フィルター](parameters.ja.md) |
| 関連先の行を取得する | [Rails の関連](associations.ja.md) |
| 主キーで 1 行取り出す | [SQLite のレコード](records.ja.md) |
| モデルのスコープや SELECT 文を移す | [SQLite の検索](queries.ja.md) |
| トランザクション内で書き込みを試す | [SQLite の書き込み](mutations.ja.md) |
| 各処理のつなぎ方を知る | [照明のデモを動かす](../demo/README.ja.md) · [結果を読む](demo.ja.md) |

## 結果を確かめる

ファイルを生成する前にレポートを読みます。生成したコードを確認してから、隔離したテスト用のデータベースで応答と保存内容を比べます。
ルートが一致しても、誰がアクセスできるか、何を返すかは分かりません。

[公開アプリで確認した範囲](../EVALUATIONS.md) · [コントリビューションのルール（英語）](../AGENTS.md)
