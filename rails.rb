# frozen_string_literal: true

# Omit line/column metadata when comparing the fixed parts of the API.
def syntax(node)
  return node unless node.is_a?(Array)
  return node.take(2) if node.first.is_a?(Symbol) && node.first.start_with?("@")

  node.map { |child| syntax(child) }
end

def action(node)
  case node
  in [:def, [:@ident, /\Acalc_[a-z][a-z0-9_]*\z/ => method, _], [:params, nil, nil, nil, nil, nil, nil, nil],
      [:bodystmt, [assignment, render], nil, nil, nil]]
    unless syntax(assignment) == syntax(parse("n = params[:n].to_i").last.first)
      abort "#{method} の入力は n = params[:n].to_i にしてください"
    end
    case render
    in [:command, [:@ident, "render", _], [:args_add_block,
        [[:bare_assoc_hash, [[:assoc_new, [:@label, "json:", _],
          [:hash, [:assoclist_from_args, [[:assoc_new, [:@label, key, _], expr]]]]]]]], false]]
      value, type = expression(expr)
      { name: method.delete_prefix("calc_"), key: key.delete_suffix(":"), value:, type: }
    else
      abort "#{method} は JSON のキーと式を1つ指定してください"
    end
  else
    abort "未対応のアクションです"
  end
end

routes, controller, header = JSON.parse(STDIN.read)
# Ripper.sexp alone loses the distinction between a newline and a literal backslash-n.
if Ripper.lex(controller).any? { |_, kind, text, _| kind == :on_tstring_beg && text != '"' }
  abort "エラー本文にはダブルクォートを使ってください"
end
case parse(controller)
in [:program, [[:class, name, parent, [:bodystmt, [guard, *methods], nil, nil, nil]]]]
  _, expected_name, expected_parent, body = parse(header + "end").last.first
  unless syntax([name, parent, guard]) == syntax([expected_name, expected_parent, body[1].first])
    abort "コントローラーまたは整数の入力チェックが対象外です"
  end
  endpoints = methods.map { |node| action(node) }
else
  abort "NumbersController の定義が必要です"
end

expected = +"Rails.application.routes.draw do\n"
endpoints.each do |endpoint|
  path = endpoint.fetch(:name)
  expected << %(  get "/#{path}/:n", to: "numbers#calc_#{path}"\n)
end
abort "ルートとアクションが一致しません" unless syntax(parse(routes)) == syntax(parse(expected + "end"))
puts JSON.generate(endpoints)
