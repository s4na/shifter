# Shifter

[English](README.md) · **日本語**

ある数に 2 を足してから 3 倍する Go のプログラムがあります。
同じ計算を Ruby にも教えられるでしょうか。

Shifter はプログラムを別の言語に書き直す道具です。
小さな計算を Go と Ruby の間で、Web アプリの一部を Go と Rails の間で移せます。
テストでは、書き直す前と後で同じ値を入れて答えを比べます。

## まず試してみる

64 ビットの環境で Go 1.26 以降と Ruby 3.3 以降を用意します。
このプロジェクトのフォルダで次のコマンドを実行してください。
この例には Rails もデータベースも要りません。

```sh
out=$(mktemp -d)
go run ./cmd/shifter to-ruby testdata/go/numbers.go > "$out/numbers.rb"
cat "$out/numbers.rb"
ruby -r "$out/numbers.rb" -e 'puts scale(5)'
```

書き直した Ruby のコードに続いて **21** と表示されます。
[元の Go のコード](testdata/go/numbers.go)では、5 に 2 を足して 7 にし、3 倍します。
5 を入れると Ruby でも同じ答えになります。

## ほかに試せること

- [元の言語に戻す](docs/functions.ja.md)手順では、各段階で 6 通りの数を試します。
- [Web のリクエストを送る](docs/http.ja.md)手順では、答えが変わる条件も探します。
- [照明のデモを動かす](demo/README.ja.md)と、2 つのアプリが SQLite から読み取った値を比べられます。
- [Go や Rails のサーバーを作る](docs/applications.ja.md)例もあります。
- [アプリを少しずつ移す](docs/projects.ja.md)ときは、どの経路に手書きの処理が必要かを調べられます。
- [公開アプリで確認した範囲](EVALUATIONS.md)には、どこまで自動で移せたかをまとめています。
- [SQLite への書き込み](docs/mutations.ja.md)を試し、変更を元に戻せます。
- [ガイド一覧](docs/README.ja.md)から、準備、対応範囲、テストの手順を探せます。

生成したコードは実行する前に読んでください。自分のアプリ、レポート、生成物は非公開で保管してください。
答えが同じだと確認できるのは、試した範囲だけです。
