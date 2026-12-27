begin
  files, actions, rules, methods = JSON.parse(STDIN.read)
  StaticInflections.read(rules) unless rules.empty?
  compiler = APICompiler.new
  compiler.request_methods = methods
  puts JSON.generate(compiler.compile(files || {}, actions))
rescue Unsupported => error
  abort error.message
end
