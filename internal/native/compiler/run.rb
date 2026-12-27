begin
  files, actions = JSON.parse(STDIN.read)
  puts JSON.generate(APICompiler.new.compile(files || {}, actions))
rescue Unsupported => error
  abort error.message
end
