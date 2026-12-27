package sqlargs_test

import (
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/sqlargs"
)

func TestPreparedReadKeepsAuthorizationAndSQLOrder(t *testing.T) {
	handler := strings.NewReplacer("db *inventory.Store", "db *inventory.Store; area int64", ",3,id)", ",s.area,id)").Replace(web)
	p := inspect(t, handler, storage)
	plan := p.Parts["sql_args"].Report.(sqlargs.Report).Plans[0]
	if plan.Read == nil || plan.Read.Kind != "record" || plan.Slots[1].Position != 2 {
		t.Fatal(plan)
	}
	run(t, p, preparedRead)
}

const preparedRead = `
events = []
receiver = lambda do |env,state,lookup|
  events << :database
  reject.call { lookup.call(3,7) }
  lookup.call
end
provider = ->(env,state) { events << :area; state.fetch(:area) }
args = [binding,call,statement]
supply = {2=>provider}
abort "receiver missing" if ShiftedArguments.read(*args,provide:supply)
abort "unknown statement" if ShiftedArguments.read(binding,call,"wrong",provide:supply,&receiver)
abort "unneeded scanner" if ShiftedArguments.read(*args,provide:supply,scanners:{2=>{}},&receiver)
[{},nil,{2=>3},{1=>provider},{1=>provider,2=>provider}].each do |wrong|
  abort "invalid provider" if ShiftedArguments.read(*args,provide:wrong,&receiver)
end
finish = flow.fetch("hooks").find { |h| h["kind"]=="finish" }
hooks = {
  flow.fetch("wrapper") => lambda do |env, state, inner|
    events << :guard
    next [403,{},[]] unless env["HTTP_X_PREVIEW"] == "yes"
    state[:area] = env.fetch("trusted_area",3)
    inner.call
  end,
  input.fetch("hook") => read,
  finish.fetch("key") => ->(env,state) { [200,{},[state.fetch(key).fetch("item").fetch("Title")]] }
}
env = request.call("7","9")
hooks[key] = ShiftedArguments.read(*args,&receiver)
abort "incomplete" unless ShiftedFlows.bind(binding,hooks).call(env).first==501 && events.empty?
hooks[key] = ShiftedArguments.read(*args,provide:supply,&receiver)
supply[2] = ->(*) { 7 }
app = ShiftedFlows.bind(binding,hooks)
abort "denied" unless app.call(env.except("HTTP_X_PREVIEW")).first==403 && events==[:guard]
ActiveRecord::Base.establish_connection(adapter:"sqlite3",database:":memory:")
db=ActiveRecord::Base.connection
db.execute("CREATE TABLE goods(id INTEGER,area INTEGER,title TEXT)")
db.execute("INSERT INTO goods VALUES (7,3,'Cedar'),(3,7,'Elm'),(7,9,'Wrong')")
[
  [env,200,"Cedar",[:guard,:area,:database]],
  [env.merge("trusted_area"=>"3"),501,"",[:guard,:area]],
  [env.merge("trusted_area"=>2**63),501,"",[:guard,:area]],
  [request.call("-7","3"),404,"404 page not found\n",[:guard,:area,:database]],
  [request.call("7x","3"),400,"Invalid\n",[:guard]]
].each do |request,status,body,order|
  events.clear
  result = app.call(request)
  abort "order or reply" unless [result.first,result.last.join,events]==[status,body,order]
end
`

func TestPreparedScalarReadUsesOnlyTheSavedInput(t *testing.T) {
	handler := strings.NewReplacer(",3,id)", ",id)", "item.Title", "item").Replace(web)
	db := strings.NewReplacer(
		"area,id int64)(Item,error)", "id int64)(string,error)",
		"var item Item", "var item string",
		` AND area = ?",id,area`, `",id`,
		"&item.Title", "&item",
	).Replace(storage)
	p := inspect(t, handler, db)
	run(t, p, `
  receiver = ->(env,state,lookup) { lookup.call }
  abort "extra provider" if ShiftedArguments.read(binding,call,statement,provide:{1=>->(*) { 4 }},&receiver)
  hook = ShiftedArguments.read(binding,call,statement,&receiver)
  env = request.call("007","2")
  state = {}
  abort "missing local" if hook.call(env,state)
  read.call(env,state)
  ActiveRecord::Base.establish_connection(adapter:"sqlite3",database:":memory:")
  db=ActiveRecord::Base.connection
  db.execute("CREATE TABLE goods(id INTEGER,title TEXT)")
  db.execute("INSERT INTO goods VALUES (7,'Cedar'),(4,'Elm')")
  abort "re-read" unless hook.call(request.call("4","2"),state) == {"item"=>"Cedar","err"=>nil}
 `)
}

func TestPreparedInlineReadRequiresTheFallbackAndScanner(t *testing.T) {
	handler := strings.NewReplacer(
		"db *inventory.Store", "db *inventory.Store; area int64",
		"id,err:=", "_,err:=",
		",3,id)", ",s.area,number(r))",
	).Replace(web) + `
func number(r *http.Request) int64 {
 raw:=r.PathValue("parent")
 if raw==""{raw=r.PathValue("area")}
 id,_:=strconv.ParseInt(raw,10,64)
 return id
}
`
	db := strings.NewReplacer(
		"struct{ Title string }", "struct{ Title string; N int64 }",
		"SELECT title", "SELECT title, id",
		"&item.Title)", "&item.Title, score{&item.N})",
	).Replace(storage) + `
type score struct{ value *int64 }
func (s score) Scan(raw any) error { *s.value=raw.(int64)+1; return nil }
`
	p := inspect(t, handler, db)
	run(t, p, `
  events = []
  receiver = ->(env,state,lookup) { events << :database; lookup.call }
  resolver = ->(kind,name,env,state) { events << [kind,name]; "" }
  provider = {2=>->(env,state) { events << :area; 3 }}
  scanners = {2=>{zero: -> { 0 }, scan: ->(raw) { events << :scan; [raw+1,nil] }}}
  args = [binding,call,statement]
  abort "missing fallback" if ShiftedArguments.read(*args,provide:provider,scanners:scanners,&receiver)
  abort "missing scanner" if ShiftedArguments.read(*args,provide:provider,resolve:resolver,&receiver)
  hook = ShiftedArguments.read(*args,provide:provider,resolve:resolver,scanners:scanners,&receiver)
  abort "missing prepared read" unless hook
  abort "invalid input" if hook.call(request.call("3","bad"),{})
  abort "lookup ran" unless events == [:area,["path","parent"]]
  events.clear
  ActiveRecord::Base.establish_connection(adapter:"sqlite3",database:":memory:")
  db=ActiveRecord::Base.connection
  db.execute("CREATE TABLE goods(id INTEGER, area INTEGER,title TEXT)")
  db.execute("INSERT INTO goods VALUES (7,3,'Cedar')")
  result = hook.call(request.call("3","7"),{})
  abort "wrong row" unless result == {"item"=>{"Title"=>"Cedar","N"=>8},"err"=>nil}
  abort "wrong order" unless events == [:area,["path","parent"],:database,:scan]
 `)
}

func TestPreparedTextInputPreservesZerosAndChecksTypes(t *testing.T) {
	handler := strings.Replace(web, ",3,id)", `,r.PathValue("area"),id)`, 1)
	db := strings.Replace(storage, "area,id int64", "area string,id int64", 1)
	p := inspect(t, handler, db)
	run(t, p, `
  entered = 0
  hook = ShiftedArguments.read(binding,call,statement) do |env,state,lookup|
    entered += 1
    lookup.call
  end
  state = {}
  read.call(request.call("7",""),state)
  abort "wrong type" if hook.call(request.call("1",3),state)
  abort "missing capture" if hook.call(request.call("1",nil),state)
  abort "receiver called" unless entered.zero?
  ActiveRecord::Base.establish_connection(adapter:"sqlite3",database:":memory:")
  db=ActiveRecord::Base.connection
  db.execute("CREATE TABLE goods(id INTEGER,area TEXT,title TEXT)")
  db.execute("INSERT INTO goods VALUES (7,'003','Cedar'),(7,'3','Elm')")
  result = hook.call(request.call("1","003".encode("US-ASCII")),state)
  abort "wrong label" unless result == {"item"=>{"Title"=>"Cedar"},"err"=>nil} && entered == 1
 `)
}
