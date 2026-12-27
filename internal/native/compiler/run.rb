begin
  files, actions, rules = JSON.parse(STDIN.read)
  StaticInflections.read(rules) unless rules.empty?
  puts JSON.generate(APICompiler.new.compile(files || {}, actions))
rescue Unsupported => error
  abort error.message
end
