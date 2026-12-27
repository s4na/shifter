package sqlargs_test

const common = `
require_relative "parts"
parts = JSON.parse(File.read("shifter-project.json")).fetch("parts")
flow = parts.dig("flows","report","flows").fetch(0)
entry = parts.dig("sql_args","report","plans").fetch(0)
binding, call, statement = entry.values_at("binding","call","statement")
key = entry.fetch("hook")
prepare = ShiftedArguments.prepare(binding,call,statement)

abort "wrong binding" if ShiftedArguments.prepare([],call,statement)
abort "wrong call" if ShiftedArguments.prepare(binding,key,statement)
abort "wrong statement" if ShiftedArguments.prepare(binding,call,"")
input = parts.dig("path_inputs","report","inputs").find { |i| i["ready"] }
read = ShiftedPaths.hook(binding,input.fetch("key"))
request = ->(slot,area) { {"REQUEST_METHOD"=>"GET","HTTP_X_PREVIEW"=>"yes","action_dispatch.request.path_parameters"=>{slot:slot,area:area}} }
reject = lambda do |&run|
  run.call
  abort "accepted invalid arguments"
rescue ArgumentError, KeyError
end
`

const query = `
env = request.call("7","3")
state = {}
reject.call { prepare.call(env,state,{2=>3}) }
read.call(env,state)
reject.call { prepare.call(env,state) }
reject.call { prepare.call(env,state,{1=>7}) }
reject.call { prepare.call(env,state,{1=>7,2=>3}) }
reject.call { prepare.call(env,{input["key"]=>{"value"=>"7","error"=>nil}},{2=>3}) }
read.call(request.call("bad","3"),state)
reject.call { prepare.call(env,state,{2=>3}) }

events = []
finish = flow.fetch("hooks").find { |h| h["kind"]=="finish" }
hooks = {
  flow.fetch("wrapper") => lambda do |env, state, inner|
    events << :guard
    next [403,{},[]] unless env["HTTP_X_PREVIEW"]=="yes"
    inner.call
  end,
  input.fetch("hook") => read,
  key => lambda do |env,state|
    values = prepare.call(env,state,{2=>3})
    events << values
    row = ShiftedQueries.fetch(entry.fetch("name"),*values)
    state[:title] = row&.first
    {"err"=>row ? nil : StandardError.new}
  end,
  finish.fetch("key") => ->(env,state) { [200,{},[state.fetch(:title)]] }
}
abort "unbound" unless ShiftedFlows.bind(binding).call(env).first == 501
app = ShiftedFlows.bind(binding,hooks)
abort "denied" unless app.call(env.except("HTTP_X_PREVIEW")).first==403 && events==[:guard]
ActiveRecord::Base.establish_connection(adapter:"sqlite3",database:":memory:")
db=ActiveRecord::Base.connection
db.execute("CREATE TABLE goods(id INTEGER,area INTEGER,title TEXT)")
db.execute("INSERT INTO goods VALUES (7,3,'Cedar'),(3,7,'Elm')")
[
  ["-7",404,"404 page not found\n",[-7,3]],
  ["7",200,"Cedar",[7,3]],
  ["7x",400,"Invalid\n",nil]
].each do |text,status,body,values|
  events.clear
  reply = app.call(request.call(text,"9"))
  actual = [reply.first,reply.last.join,events]
  abort actual.inspect unless actual==[status,body,[:guard,values].compact]
end
`
