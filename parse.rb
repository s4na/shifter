# frozen_string_literal: true

require "ripper"
require "json"

def statements(nodes)
  nodes.reject { |node| node == [:void_stmt] }
end

# Only these operators have the same meaning on the supported domain.
def expression(node)
  case node
  in [:var_ref, [:@ident, name, _]]
    [name, "int"]
  in [:@int, /\A(?:0|[1-9][0-9]*)\z/ => value, _]
    [value, "int"]
  in [:var_ref, [:@kw, "true" | "false" => value, _]]
    [value, "bool"]
  in [:paren, [inner]]
    expression(inner)
  in [:unary, :-@ | :! => op, inner]
    value, = expression(inner)
    op == :! ? ["(!#{value})", "bool"] : ["(-#{value})", "int"]
  in [:binary, left, op, right] if %i[+ - * == != < <= > >= && ||].include?(op)
    x, = expression(left)
    y, = expression(right)
    ["(#{x} #{op} #{y})", %i[+ - *].include?(op) ? "int" : "bool"]
  else
    abort "未対応の式です (#{node.first})"
  end
end

def result(nodes)
  case statements(nodes)
  in [[:return, [:args_add_block, [node], false]]]
    expression(node)
  in [node]
    expression(node)
  else
    abort "戻り値を1つの式で指定してください"
  end
end

def function(node)
  case node
  in [:def, [:@ident, name, _], args, [:bodystmt, body, nil, nil, nil]]
    args = args[1] if args.first == :paren
    unless args in [:params, [[:@ident, param, _]], nil, nil, nil, nil, nil, nil]
      abort "#{name} は引数を1つにしてください"
    end
    data = { name:, param: }
    case statements(body)
    in [[:if, test, yes, [:else, no]]]
      data[:condition], = expression(test)
      data[:value], data[:type] = result(yes)
      data[:other], = result(no)
    else
      data[:value], data[:type] = result(body)
    end
    data
  else
    abort "メソッド定義だけを指定してください"
  end
end

tree = Ripper.sexp(STDIN.read) or abort "Ruby の構文を確認してください"
puts JSON.generate(statements(tree.last).map { |node| function(node) })
