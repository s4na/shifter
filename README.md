# Shifter

Shifter は Go と Ruby の小さな関数を双方向に変換します。変換したコードを読み直して元の言語に戻し、途中のコードも実行して結果を比べます。

## 実装計画

- [x] 関数の計算結果を確かめる
  - [x] Go → Ruby → Go
  - [x] Ruby → Go → Ruby
- [ ] GET リクエストに対する HTTP ステータスと JSON を確かめる
  - [ ] Go → Rails → Go
  - [ ] Rails → Go → Rails

各段階で両言語に手書きのサンプルを用意します。元のコード、中間コード、元の言語に戻したコードに同じ入力を渡し、3つとも期待値と一致するか確かめます。

## 関数を試す

64 ビット環境で Go 1.26 以降と Ruby 3.3 以降を用意してください。Ruby の構文解析に標準ライブラリの Ripper を使います。リポジトリのルートで次を実行します。

```sh
go test -v -count=1 -run '^TestRoundTrip$' .
```

[Go](testdata/go/numbers.go) と [Ruby](testdata/ruby/numbers.rb) から始めて、負数、ゼロ、条件の境界を含む6通りで、計算と真偽値を確かめます。例えば 5 を渡すと、どの段階でも scale は 21、active は true、price は 10 を返します。

生成したコードを読むには、変換結果を新しいディレクトリに保存します。

```sh
out=$(mktemp -d)
go run ./cmd/shifter to-ruby testdata/go/numbers.go > "$out/numbers.rb"
go run ./cmd/shifter to-go "$out/numbers.rb" > "$out/restored.go"

go run ./cmd/shifter to-go testdata/ruby/numbers.rb > "$out/numbers.go"
go run ./cmd/shifter to-ruby "$out/numbers.go" > "$out/restored.rb"
cat "$out/restored.go" "$out/restored.rb"
```

Go からは `github.com/s4na/shifter` の `ToRuby` と `ToGo` にソースを `[]byte` で渡します。どちらも変換後の `[]byte` とエラーを返します。変換時に入力コードは実行されません。

### 対応範囲

- Go は `package main` の関数、Ruby はトップレベルのメソッドを扱います。名前は英小文字で始め、両言語の予約語を避けてください。
- 引数は整数1つ、戻り値は整数か真偽値です。Go では `int` と `bool` を使います。
- 10進整数、加減乗算、比較、`!`、`&&`、`||` と、各分岐で値を返す1段の `if` と `else` に対応します。
- 入力と途中の計算結果がすべて Go の `int` に収まる範囲で使ってください。オーバーフローは検出しません。
- 負数で結果が異なる除算や剰余、関数呼び出し、代入など、対象外の式はエラーになります。コメントや書式は保存されません。

テストで確かめられるのは実行した入力の範囲です。
