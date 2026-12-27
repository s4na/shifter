# 照明の応答と保存された行を比べる

[English](demo.md) · **日本語** · [ガイド一覧](README.ja.md)

先に[デモを実行](../demo/README.ja.md)します。両方向とも、手書きのアプリと [Shifter がハンドラーまで生成したアプリ](applications.ja.md) 2 つを使います。
各段階で同じテストデータを別々の SQLite ファイルに用意し、ステータス、Content-Type、JSON の値と、順番を含めた行の一覧を確認します。

## 6 件のリクエストで確認すること

| GET のパス | 期待する結果 |
| --- | --- |
| `/halls/east/lamps` | ID 1、3 の順で、ワット数は 0 と null |
| `/halls/west/lamps` | ID 2 だけ |
| `/halls/empty/lamps` | 空配列 |
| `/lamps/2` | 40 ワットの照明 |
| `/lamps/3` | ワット数が null の照明 |
| `/lamps/9` | ステータス 404 と `{"error":"missing"}` |

## 各段階を 2 つずつ比べる

各デモの `--equiv` には、`equiv traces --requirements` で項目へのポインターを指定できる版の
[Equivalence](https://github.com/s4na/equivalence/blob/main/docs/runtime.ja.md) を使います。
テスト計画から必須の項目を決めます。各応答でステータスと本文を確認し、サーバー全体と書き込みのデモではメディア型も必須にします。
Rails の書き込みデモの例外ページでは、HTTP のうちステータスだけが必須です。
書き込みのデモではリクエストごとに SQLite の記録も必須です。

```sh
ruby demo/full.rb --equiv
```

両方向でそれぞれ 3 組を比較します。各組で HTTP 6 件、SQLite 1 件が一致します。
続いて両方の記録から SQLite、HTTP 応答全体、HTTP 応答の本文だけをそれぞれ 1 件ずつ除いた 3 通りを試します。
それぞれ `unknown`（終了コード **2**）を返せば成功です。すべての結果が期待どおりならデモ自体は **0** で終了します。

## 処理ごとの変換と意図的な差を試す

`ruby demo/check.rb` では、生成したルート、レコード、検索処理に手書きのハンドラーをつなぎます。
移行方向ごとに同じテスト用の SQLite ファイルを共有します。

リポジトリのルートで次を実行します。

```sh
ruby demo/check.rb --equiv
```

デモでは両方向で計 12 件の HTTP ステータスと JSON を記録します。
移行方向ごとに、Rails の検証直後と Go の検証直後に別の接続で全行を読み取ります。
これらの記録を `equiv traces` に渡します。
3 回の比較が次の表のとおりになれば成功です。
最初の `equiv traces` の終了コードは **0**、差を検出する残りの 2 回は **1** です。
デモ全体は期待した差を確認すると **0** を返します。

| テスト用 DB の状態 | HTTP の差 | SQLite の差 |
| --- | ---: | ---: |
| 元のまま | 0 / 12 | 0 / 2 |
| 一覧にも詳細にも出ない照明を追加 | 0 / 12 | 1 / 2 |
| さらに、存在しなかった ID 9 を追加 | 1 / 12 | 1 / 2 |

行を追加した後は移行先の Rails だけで応答を取り直します。
最後の `GET /lamps/9` は 404 から 200 に変わります。
照合するのは観測時点の行と HTTP 応答です。
発行した SQL や途中で取り消された処理は比較しません。

## 生成した処理をつなぐ

| 移行方向 | 一覧 | 詳細 | ハンドラーの接続 |
| --- | --- | --- | --- |
| Rails → Go | [スコープ](../demo/rails/app/models/lamp.rb)から生成した `queries.Run` | [スキーマ](../demo/rails/db/schema.rb)から生成した `records.FindLamps` | [Go の実装](../demo/go/port_test.go)で `shifted.Bind` に渡す |
| Go → Rails | [SELECT 文](../demo/go/app.go)から生成した `ShiftedQueries.fetch` | [テーブル定義](../demo/go/schema.sql)から生成した `ShiftedRecords::LampsRow` | [Rails の実装](../demo/port.rb)で `shifted_resolver` に登録する |

[検証スクリプト](../demo/check.rb)は移行元のスキーマごとに SQLite ファイルを作ります。
各方向で元の実装と移行先が同じファイルを読み取り専用で開きます。
Rails には Rack、Go には `httptest` で同じ GET リクエストを渡し、HTTP ステータスと JSON を手書きの期待値および相手の応答と照合します。

一覧では部屋の絞り込み、ID 順、空配列を、詳細では数値、NULL、見つからない ID の 404 を確認します。
デモでは数値の ID を使います。
不正な URL、認証、更新処理、スキーマの変更は検証の対象外です。
