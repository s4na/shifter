# Go と Ruby の関数を変換する

[English](functions.md) · **日本語** · [ガイド一覧](README.ja.md)

[実行環境](development.ja.md)を用意します。この例には Go と Ruby だけが必要です。
Ruby の構文解析には Ripper を使います。変換中に入力コードを実行することはありません。

## 両方向で往復する

```sh
go test -v -count=1 -run '^TestRoundTrip$' .
```

テストでは、手書きの [Go の関数](../testdata/go/numbers.go)と [Ruby のメソッド](../testdata/ruby/numbers.rb)から始めます。
それぞれ別の言語に変換し、もう一度元の言語に戻します。両方向とも 3 段階すべてで `6 cases OK` と表示されることを確認してください。

入力は −3、0、4、5、9、10 です。例えば 5 を渡すと、`scale` は 21、`active` は `true`、`price` は 10 を返します。
テストで確認できるのは、実行した入力の範囲です。

## 生成したコードを読む

両方向の結果を一時ディレクトリに保存します。変換したコードは標準出力に出ます。
最後のコマンドで、元の言語に戻したファイルの内容を確認できます。

```sh
out=$(mktemp -d)
go run ./cmd/shifter to-ruby testdata/go/numbers.go > "$out/numbers.rb"
go run ./cmd/shifter to-go "$out/numbers.rb" > "$out/restored.go"

go run ./cmd/shifter to-go testdata/ruby/numbers.rb > "$out/numbers.go"
go run ./cmd/shifter to-ruby "$out/numbers.go" > "$out/restored.rb"
cat "$out/restored.go" "$out/restored.rb"
```

Go からは `github.com/s4na/shifter` をインポートし、`ToRuby` と `ToGo` にソースを `[]byte` で渡します。
どちらも変換後の `[]byte` とエラーを返します。

## 対応範囲

- Go は `package main` の関数、Ruby はトップレベルのメソッドを扱います。名前は英小文字で始め、両言語の予約語を避けてください。
- 引数は整数 1 つ、戻り値は整数か真偽値です。Go では `int` と `bool` を使います。
- 10 進整数、加減乗算、比較、`!`、`&&`、`||` と、各分岐で値を返す 1 段の `if` と `else` に対応します。
- 入力と途中の計算結果がすべて Go の `int` に収まる範囲で使ってください。オーバーフローは検出しません。
- 負数で結果が異なる除算や剰余、関数呼び出し、代入など、対象外の式はエラーになります。コメントや書式は保存されません。
