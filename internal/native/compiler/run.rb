begin
  files, actions, rules, methods, views = JSON.parse(STDIN.read)
  StaticInflections.read(rules) unless rules.empty?
  compiler = APICompiler.new
  compiler.request_methods = methods
  compiler.available_views = views
  source = compiler.compile(files || {}, actions)
  puts JSON.generate(source: source, views: compiler.used_views)
rescue Unsupported => error
  abort error.message
end
