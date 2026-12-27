# Rails のルールで JSON の入力項目を絞り込む

[English](parameters.md) · **日本語** · [ガイド一覧](README.ja.md)

リクエストには、コントローラーが求めていない項目も含まれることがあります。
Strong Parameters の式を Go に移すと、変更内容を検証する前に同じ項目を絞り込めます。
Shifter はアプリを起動せず、手元の Ruby コードを読み取ります。

## フィルターを調べる

[実行環境](development.ja.md)を用意します。
`app/controllers` または単一の `controller.rb` がある Rails のルートを指定します。

```sh
out=$(mktemp -d)
mkdir -p "$out/shop/app/controllers"
cat > "$out/shop/app/controllers/labels_controller.rb" <<'RUBY'
class LabelsController < ActionController::API
  def label_params
    params.expect(label: [:name, :shown, tags: [], box: [:code]])
  end
end
RUBY
go run ./cmd/shifter params to-go "$out/shop"
go run ./cmd/shifter params to-go "$out/shop" "$out/params"
```

最初のコマンドでは `filters` が 1 件、`issues` が 0 件になります。
次のコマンドで新しいディレクトリに `params.go` と `params.json` を生成します。
フィルター名にはメソッド名を使い、重複したら `_2` などを付けます。
変換のたびに元のファイル、行、1 から数えたバイト単位の列、許可した項目を確認してフィルターを選んでください。
プロジェクトでは[元の呼び出し位置でフィルターを使えます](rails-inputs.ja.md)。

検査結果と生成物は公開しないでください。
通常は `issues` に未対応箇所があると生成を中止します。
内容を確認した上で、対応分だけを移す場合は `params --partial to-go` を使います。

## 生成したコードを使う

同じ端末で次の例を実行します。
Go のパッケージは標準ライブラリを使い、実行時に JSON の設定ファイルを必要としません。

```sh
cat > "$out/go.mod" <<'MOD'
module example.invalid/shop

go 1.26
MOD
cat > "$out/main.go" <<'GO'
package main

import (
    "encoding/json"
    "log"
    "os"

    "example.invalid/shop/params"
)

func main() {
    body := []byte(`{"label":{"name":"sky","shown":false,"tags":["blue"],"level":9}}`)
    fields, err := params.Object("label_params", body)
    if err != nil {
        log.Fatal(err)
    }
    if err := json.NewEncoder(os.Stdout).Encode(fields); err != nil {
        log.Fatal(err)
    }
}
GO
(cd "$out" && GOWORK=off go run .)
```

出力は `{"name":"sky","shown":false,"tags":["blue"]}` です。
許可していない `level` は除外されます。
フィルター名はハンドラー側で固定し、本文を読み取る前にサイズを制限してください。
エラーがあれば保存を中止してください。

- `Filter(name, body)` は許可した値を返します。
  `expect` の引数が 1 つならその値、複数なら宣言順のリストになります。
  数値は `json.Number` です。`Object(name, body)` は結果がオブジェクトの場合だけ成功します。
- `params.require(:label).permit(:name)` は絞り込む前にルートの値を確認します。
  未許可の項目だけを持つオブジェクトなら結果は空のオブジェクトです。
  `params.expect(label: [:name])` は絞り込んでから確認するので、同じ入力で `ErrMissing` になります。
  必須のスカラー値には `false` や 0 も使えます。
  `params.permit(:name)` は最上位の項目を絞り込みます。
- オブジェクトが必要なときに型が違うと `ErrShape`、未生成のフィルターを選ぶと `ErrUnknown` を返します。
  不正な入力、重複したキー、最上位がオブジェクト以外の本文、100 階層を超える入れ子には `ErrInvalidJSON` を返します。
- `tags: []` はスカラーの配列を許可します。
  `expect` ではオブジェクトに `box: [:code]`、オブジェクトの配列に `boxes: [[:code]]` を使います。
  `permit` では前者も配列を受け付けます。
  数字のキーでまとめた子要素や `at(1i)` のような分割項目は Rails の規則に従います。
  既定では配列から null を取り除きます。オブジェクトの値の null はスカラーとして扱います。

## 対応範囲

比較したのは JSON オブジェクトの本文と Rails 8.1 の既定の動作です。
クエリ文字列、ルートの値、入力の自動ラップ、未許可項目に対する独自の設定、ファイルやフォームは対象外です。
宣言のキーは英字かアンダースコアで始め、半角の英数字、アンダースコア、ハイフンを使います。
全項目を許可するハッシュ、`permit!`、動的な項目、単独の `require`、絞り込み後に続くメソッドの呼び出しには対応していません。
間接的な呼び出しは検出できない場合があります。

このコマンドは標準の `params` メソッドを前提に個々のフィルターを移します。
周囲の条件、認証、認可、入力の検証、DB への書き込みは別途確認してください。
