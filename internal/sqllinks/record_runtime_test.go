package sqllinks_test

const recordTest = `
require_relative "parts"
parts = JSON.parse(File.read("shifter-project.json")).fetch("parts")
flow = parts.dig("flows","report","flows").fetch(0)
read = parts.dig("sql_links","report","records").fetch(0)
args = parts.dig("sql_args","report","plans").fetch(0)
binding,key = read.values_at("binding","hook")
prepare = ShiftedArguments.prepare(binding,args.fetch("call"),args.fetch("statement"))
events = []
bad = StandardError.new("bad level")
scanners = {2 => {zero: -> {0}, scan: lambda do |raw|
  events << :scan
  raw.is_a?(Integer) && raw>=0 ? [raw+1,nil] : [0,bad]
end}}
receiver = lambda do |env,state,lookup|
  values = prepare.call(env,state,{2=>state.fetch(:area)})
  events << values
  lookup.call(*values)
end
abort "scalar" if ShiftedReads.hook(binding,key,&receiver)
abort "receiver" if ShiftedReads.record(binding,key,scanners: scanners)
abort "different binding" if ShiftedReads.record([],key,scanners: scanners,&receiver)
[{}, {1=>scanners[2]}, {2=>{}}, {2=>scanners[2],3=>scanners[2]}].each do |config|
  abort "invalid scanners" if ShiftedReads.record(binding,key,scanners: config,&receiver)
end

pick = ->(kind){flow.fetch("hooks").find { |h| h["kind"]==kind && !h["responder"] }.fetch("key")}
reply = flow.fetch("hooks").find { |h| h.key?("responder") }
hooks = {
  flow.fetch("wrapper") => lambda do |env,state,inner|
    events << :guard
    next [403,{},[]] unless env["HTTP_X_PREVIEW"]=="yes"
    state[:area]=3
    inner.call
  end,
  key => ShiftedReads.record(binding,key,scanners: scanners,&receiver),
  pick.call("finish") => lambda do |env,state|
    item = state.fetch(key).fetch("item")
    [200,{},[item.fetch("Label")+item.fetch("Level").to_s+item.fetch("Category")]]
  end
}
failures = []
responders = {
  reply.fetch("responder") => lambda do |env,state,error|
    abort "error identity" unless error.equal?(state.fetch(key).fetch("err"))
    failures << [error,state.fetch(key).fetch("item")]
    [404,{},["Missing\n"]]
  end
}
request = ->(slot){{"HTTP_X_PREVIEW"=>"yes","action_dispatch.request.path_parameters"=>{id:slot}}}
missing = ShiftedReads.record(binding,key,&receiver)
app = ShiftedFlows.bind(binding,hooks.merge(key=>missing),responders)
abort "preflight" unless app.call(request.call("7")).first==501 && events.empty?
app = ShiftedFlows.bind(binding,hooks,responders)
abort "denied" unless app.call({}).first==403 && events==[:guard]
abort "no database" unless app.call(request.call("7")).first==501
ActiveRecord::Base.establish_connection(adapter: "sqlite3",database: ":memory:")
db=ActiveRecord::Base.connection
db.execute("CREATE TABLE goods(id INTEGER,area INTEGER,label TEXT,level INTEGER,category TEXT)")
db.execute("INSERT INTO goods VALUES(7,3,'book',2,'a'),(8,3,'bag',-1,'b'),(9,3,NULL,2,'b'),(10,3,'lamp',4,NULL)")
events.clear
abort "success" unless app.call(request.call("007"))==[200,{},["book3a"]] && events==[:guard,[7,3],:scan]
[
 ["6",ShiftedReads::NoRows,["",0,""],false],
 ["8",StandardError,["bag",0,""],true],
 ["9",TypeError,["",0,""],false],
 ["10",TypeError,["lamp",5,""],true]
].each do |id,klass,fields,scanned|
 events.clear
 abort "error response" unless app.call(request.call(id)).first==404
 error,item=failures.pop
 abort "wrong error" unless error.class==klass && (id!="8" || error.equal?(bad))
 abort "wrong fields" unless item.values_at("Label","Level","Category")==fields
 abort "unexpected scan" unless events.include?(:scan)==scanned
end
broken = ShiftedReads.record(binding,key,scanners: {2=>{zero: -> {0},scan: ->(_){nil}}},&receiver)
begin
 ShiftedFlows.bind(binding,hooks.merge(key=>broken),responders).call(request.call("7"))
 abort "invalid scanner result"
rescue ArgumentError
end
db.execute("DROP TABLE goods")
abort "db error" unless app.call(request.call("7")).first==404 && failures.last.first.is_a?(ActiveRecord::ActiveRecordError)
`
