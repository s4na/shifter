package main

import (
	"context"
	"database/sql"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type klass string
type object struct {
	name       string
	attrs      *dict
	persisted  bool
	primary    string
	originalID any
}
type block func(...any) any
type frame struct{ v *vm }
type vm struct {
	db      *sql.DB
	ctx     context.Context
	tx      *sql.Tx
	dialect string
	models  map[string]*modelSpec
	readers map[string]func(*object) any
}

func arg(args []any, i int) any {
	if i >= len(args) {
		return nil
	}
	return args[i]
}
func raise(name string) { panic(name) }
func (v *vm) matches(err any, names []string) bool {
	name, ok := err.(string)
	return ok && slices.Contains(names, name)
}
func (c *frame) asList(x any) (*list, bool) {
	items, ok := x.(*list)
	return items, ok
}
func (c *frame) send(x any, name string, args []any, b block) any {
	if override := c.v.readers[name]; override != nil {
		return override(x.(*object))
	}
	if result, ok := c.primitive(x, name, args, b); ok {
		return result
	}
	return c.call(x, name, args...)
}
func (c *frame) call(x any, name string, args ...any) any {
	value, ok := c.record(x, name, args, nil)
	if !ok {
		panic(name)
	}
	return value
}
func fixture(t *testing.T) *frame {
	db, err := sql.Open("sqlite3", "file::memory:?_txlock=immediate&_foreign_keys=on")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
		CREATE TABLE rooms (number INTEGER PRIMARY KEY,label TEXT,lit BOOLEAN);
		CREATE TABLE lights (id INTEGER PRIMARY KEY,room INT REFERENCES rooms(number),position INT,lux INT CHECK(lux>=0));
		CREATE TABLE tags (room INT REFERENCES rooms(number),code TEXT,caption TEXT,token TEXT UNIQUE,PRIMARY KEY(code,room));
		INSERT INTO rooms VALUES(4,'arch',1),(8,'desk',0),(9,'shed',NULL);
		INSERT INTO lights VALUES(10,4,2,80),(11,4,1,60),(12,8,1,30);
		INSERT INTO tags VALUES(8,'x','original','reserved');
	`)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	v := &vm{db: db, ctx: ctx, dialect: "sqlite3"}
	v.model("Room", "rooms", "number")
	v.model("Light", "lights", "id")
	v.model("Tag", "tags", "id")
	v.association("Room", "lights", "has_many", "Light", "room", "position")
	v.association("Room", "tags", "has_many", "Tag", "room", "")
	v.association("Light", "area", "belongs_to", "Room", "room", "")
	return &frame{v: v}
}

const dbError = "ActiveRecord::ActiveRecordError"

func expect(t *testing.T, want string, f func()) {
	t.Helper()
	defer func() {
		if got := recover(); got != want {
			t.Fatalf("got %v, want %s", got, want)
		}
	}()
	f()
}
func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
func TestRelations(t *testing.T) {
	c := fixture(t)
	room, light := klass("Room"), klass("Light")
	scope := c.call(light, "where", hash(sym("room"), array(int64(8), int64(4))))
	group := c.call(c.call(scope, "group", sym("room")), "count").(*dict)
	equal(t, group.Data[int64(4)], int64(2))
	equal(t, group.Data[int64(8)], int64(1))
	q := c.call(c.call(scope, "where"), "not", hash("id", int64(11)))
	q = c.call(c.call(q, "joins", sym("area")), "order", sym("lux"))
	pairs := c.call(q, "pluck", sym("id"), "rooms.label")
	equal(t, pairs, array(array(int64(12), "desk"), array(int64(10), "arch")))
	equal(t, c.call(c.call(q, "limit", int64(1)), "pluck", sym("id")), array(int64(12)))
	equal(t, c.call(scope, "count"), int64(3))
	equal(t, c.call(c.call(light, "where", hash("id", array())), "exists?"), false)
	equal(t, c.call(c.call(room, "where", hash("lit", array(false, nil))), "count"), int64(2))
	rooms := c.call(room, "preload", sym("lights"))
	index, ok := c.record(rooms, "index_by", nil, func(items ...any) any { return c.call(items[0], "number") })
	if !ok {
		t.Fatal("index")
	}
	book := index.(*dict).Data
	equal(t, c.call(book[int64(4)], "lit"), true)
	equal(t, c.call(book[int64(8)], "lit"), false)
	equal(t, c.call(book[int64(9)], "lit"), nil)
	first := c.call(c.call(light, "preload", sym("area")), "first")
	c.v.db = nil // both directions were loaded, including the empty collection
	equal(t, c.call(c.call(first, "area"), "label"), "arch")
	equal(t, c.call(c.call(book[int64(9)], "lights"), "length"), int64(0))
	only := hash(sym("only"), array(sym("lux")))
	items := c.call(c.call(book[int64(4)], "lights"), "as_json", only)
	equal(t, items, array(hash("lux", int64(60)), hash("lux", int64(80))))
	expect(t, dbError, func() { c.call(room, "find", int64(4)) })
}

func TestRelationToArrayKeepsLoadedRows(t *testing.T) {
	c := fixture(t)
	query := c.call(klass("Light"), "where", hash("room", int64(4)))
	rows := c.call(query, "to_a").(*list)
	c.v.db = nil // use the loaded records throughout
	visited := 0
	_, ok := c.record(query, "each", nil, func(args ...any) any {
		visited++
		if visited > 2 {
			t.Fatal("appending to the returned array extended the relation")
		}
		*rows = append(*rows, args[0])
		return nil
	})
	if !ok || visited != 2 || len(*rows) != 4 {
		t.Fatal("expected two records appended to the local array")
	}
	equal(t, c.call(query, "size"), int64(2))
	again := c.call(query, "to_a").(*list)
	if rows == again || len(*again) != 2 || (*again)[0] != (*rows)[0] {
		t.Fatal("expected an independent array with the same record objects")
	}
}

func TestRelationPresence(t *testing.T) {
	c := fixture(t)
	room := klass("Room")
	found := c.call(room, "where", hash("label", "arch"))
	missing := c.call(room, "where", hash("label", "absent"))
	for _, method := range []string{"present?", "any?"} {
		equal(t, c.call(found, method), true)
		equal(t, c.call(missing, method), false)
	}
	equal(t, c.call(found, "blank?"), false)
	equal(t, c.call(missing, "blank?"), true)
	equal(t, c.call(missing, "presence"), nil)
	if c.call(found, "presence") != found {
		t.Fatal("lost the original relation")
	}
	if _, ok := c.record(room, "present?", nil, nil); ok {
		t.Fatal("queried a class for presence")
	}
	pending := c.call(room, "limit", int64(1))
	c.v.db = nil
	if _, ok := c.record(pending, "any?", []any{room}, nil); ok {
		t.Fatal("ignored a pattern")
	}
}

func TestScopedWritesAndValidation(t *testing.T) {
	c := fixture(t)
	room := c.call(klass("Room"), "find", int64(4))
	tags := c.call(room, "tags")
	code := hash(sym("code"), "x")
	equal(t, c.call(tags, "length"), int64(0))
	c.call(tags, "insert", code)
	c.call(tags, "insert", code)
	equal(t, c.call(tags, "length"), int64(1))
	attrs := hash("code", "x", "caption", "' quoted ?")
	opts := hash(sym("update_only"), array(sym("caption")))
	c.call(tags, "upsert", attrs, opts)
	c.call(tags, "upsert", attrs, opts)
	expect(t, dbError, func() {
		c.call(tags, "upsert", hash("code", "new", "token", "reserved", "caption", "changed"), opts)
	})
	equal(t, c.call(tags, "pluck", sym("caption")), array("' quoted ?"))
	equal(t, c.call(tags, "exists?", hash("caption", "' quoted ?")), true)
	equal(t, c.call(c.call(tags, "where", code), "delete_all"), int64(1))
	equal(t, c.call(klass("Tag"), "pluck", sym("caption")), array("original"))
	for _, run := range []func(){
		func() { c.call(tags, "insert", hash("room", int64(8), "code", "x")) },
		func() { c.call(tags, "insert", hash("RoOm", int64(8), "code", "extra")) },
		func() { c.call(tags, "insert", hash("code", "new", "CODE", "other")) },
		func() { c.call(room, "update!", hash("NUMBER", int64(7))) },
		func() { c.call(tags, "upsert", attrs, hash(sym("update_only"), array(sym("room")))) },
		func() { c.call(tags, "pluck", "caption, code") },
		func() { c.call(tags, "pluck", "other.caption") },
		func() { c.call(tags, "where", hash("room OR 1", int64(4))) },
		func() { c.call(tags, "order", "code;") },
		func() { c.call(tags, "limit", int64(-1)) },
		func() { c.call(klass("Tag"), "delete_all") },
		func() { c.call(tags, "insert", hash("code", "x", sym("code"), "y")) },
	} {
		expect(t, dbError, run)
	}
}

func TestSQLiteUpsertTargetsOnlyThePrimaryKey(t *testing.T) {
	c := fixture(t)
	tags := c.call(c.call(klass("Room"), "find", int64(8)), "tags").(*relation)
	updates := array(sym("caption"))
	opts := hash(sym("update_only"), updates)
	data := hash("code", "other", "token", "reserved", "caption", "changed")
	expect(t, dbError, func() { c.call(tags, "upsert", data, opts) })
	equal(t, c.call(tags, "pluck", "code", "caption"), array(array("x", "original")))
	query, _ := tags.insertSQL(data, updates)
	if !strings.Contains(query, "ON CONFLICT (`code`, `room`) DO UPDATE") {
		t.Fatal(query)
	}
	if _, err := c.v.db.Exec("CREATE TABLE labels(code TEXT UNIQUE, caption TEXT)"); err != nil {
		t.Fatal(err)
	}
	c.v.model("Label", "labels", "id")
	expect(t, dbError, func() { c.call(klass("Label"), "upsert", hash("code", "x", "caption", "test"), opts) })
	equal(t, c.call(klass("Label"), "count"), int64(0))
}

func TestZeroChangesNeedTheExactKeyAndSelectedValues(t *testing.T) {
	c := fixture(t)
	tags := c.call(c.call(klass("Room"), "find", int64(8)), "tags").(*relation)
	updates := array(sym("caption"))
	tags.confirmUnchanged(hash("code", "x", "token", "ignored", "caption", "original"), updates)
	for _, bad := range []*dict{
		hash("caption", "original"),
		hash("code", "different", "caption", "original"),
		hash("code", "x", "caption", "different"),
	} {
		expect(t, dbError, func() { tags.confirmUnchanged(bad, updates) })
	}
}

func TestTransactions(t *testing.T) {
	c := fixture(t)
	m := klass("Light")
	x := c.call(m, "find", int64(11))
	equal(t, c.call(m, "find_by", hash("id", int64(1))), nil)
	expect(t, "ActiveRecord::RecordNotFound", func() { c.call(m, "find", int64(1)) })
	expect(t, dbError, func() {
		c.record(m, "transaction", nil, func(...any) any {
			c.call(x, "update!", hash(sym("lux"), int64(20)))
			c.call(x, "update!", hash(sym("lux"), int64(-1)))
			return nil
		})
	})
	equal(t, c.call(c.call(x, "reload"), "lux"), int64(60))
	n, _ := c.record(m, "transaction", nil, func(...any) any {
		locked := c.call(c.call(m, "lock"), "find", int64(11))
		c.call(locked, "update!", hash("lux", int64(50)))
		return c.call(c.call(x, "reload"), "slice", sym("lux"))
	})
	equal(t, n, hash("lux", int64(50)))
	if c.v.tx != nil {
		t.Fatal("transaction still bound")
	}
	c.record(m, "transaction", nil, func(...any) any {
		c.call(x, "update!", hash("lux", int64(90)))
		raise("ActiveRecord::Rollback")
		return nil
	})
	equal(t, c.call(c.call(x, "reload"), "lux"), int64(50))
}

func TestMySQLStatements(t *testing.T) {
	c := fixture(t)
	c.v.ormColumns(c.v.models["Tag"])
	c.v.dialect = "mysql"
	tags := &relation{v: c.v, model: c.v.models["Tag"], scope: "room", scopeValue: int64(8)}
	attrs := hash("code", "x", "caption", "side")
	query, args := tags.insertSQL(attrs, array(sym("caption")))
	if !strings.Contains(query, "ON DUPLICATE KEY UPDATE") || strings.Contains(query, "side") {
		t.Fatal(query)
	}
	equal(t, args, []any{"x", "side", int64(8), int64(8), "side"})
	lock := tags.chain("lock", nil)
	s, p := lock.selectSQL(nil, false)
	if !strings.HasSuffix(s, " FOR UPDATE") {
		t.Fatal(s)
	}
	equal(t, p, []any{int64(8)})
	equal(t, ormValue([]byte("1"), "TINYINT", true), true)
	equal(t, ormValue([]byte("1"), "TINYINT", false), int64(1))
}

func TestAutomaticTimestamps(t *testing.T) {
	c := fixture(t)
	if _, err := c.v.db.Exec(`
		CREATE TABLE readings (
			id INTEGER PRIMARY KEY, quantity INTEGER,
			created_at DATETIME(6) NOT NULL, updated_at DATETIME(6) NOT NULL,
			created_on DATE NOT NULL, updated_on DATE NOT NULL
		)`); err != nil {
		t.Fatal(err)
	}
	c.v.model("Reading", "readings", "id")
	m := klass("Reading")
	id := int64(1)
	row := hash("id", id, "quantity", nil)
	c.call(m, "insert", row)
	x := c.call(m, "find", id)
	created := c.call(x, "created_at").(string)
	if _, err := time.Parse("2006-01-02 15:04:05.000", created); err != nil {
		t.Fatal(err)
	}
	equal(t, c.call(x, "updated_at"), created)
	equal(t, c.call(x, "created_on"), created[:10])
	equal(t, c.call(x, "updated_on"), created[:10])
	const old = "2001-01-01 01:02:03"
	c.call(x, "update!", hash("updated_at", old, "updated_on", "2001-01-01"))
	c.call(x, "update!", hash("quantity", nil))
	opts := hash(sym("update_only"), array(sym("quantity")))
	c.call(m, "upsert", row, opts)
	c.call(m, "insert", row)
	c.call(x, "reload")
	equal(t, c.call(x, "updated_at"), old)
	equal(t, c.call(x, "updated_on"), "2001-01-01")
	change := hash("id", id, "quantity", int64(8), "updated_at", old)
	c.call(m, "upsert", change, opts)
	c.call(x, "reload")
	equal(t, c.call(x, "created_at"), created)
	equal(t, c.call(x, "quantity"), int64(8))
	if c.call(x, "updated_at") == old || c.call(x, "updated_on") == "2001-01-01" {
		t.Fatal("upsert missed update times")
	}
	c.call(m, "upsert", change, hash(sym("update_only"), array(sym("quantity"), sym("updated_at"))))
	c.call(x, "reload")
	equal(t, c.call(x, "updated_at"), old)
	c.call(x, "update!", hash("quantity", int64(9)))
	updated := c.call(x, "updated_at").(string)
	if updated == old {
		t.Fatal("update! missed update time")
	}
	c.call(x, "reload")
	equal(t, c.call(x, "updated_at"), updated)
	equal(t, c.call(x, "created_at"), created)
	c.call(m, "insert", hash("id", int64(2), "created_at", old, "updated_at", old))
	y := c.call(m, "find", int64(2))
	equal(t, c.call(y, "created_at"), old)
	equal(t, c.call(y, "updated_at"), old)
	expect(t, dbError, func() { c.call(m, "insert", hash("id", int64(3), "updated_at", nil)) })
}

func TestScopedMySQLTimestamps(t *testing.T) {
	c := fixture(t)
	c.v.dialect = "mysql"
	model := c.v.models["Tag"]
	model.columns = map[string]string{"room": "INT", "code": "TEXT", "caption": "TEXT", "created_at": "DATETIME(6)", "updated_at": "DATETIME(6)"}
	r := &relation{v: c.v, model: model, scope: "room", scopeValue: int64(8)}
	input := hash("code", "x", "caption", nil)
	query, params := r.insertSQL(input, nil)
	if strings.Count(query, "CURRENT_TIMESTAMP(6)") != 2 {
		t.Fatal(query)
	}
	equal(t, params, []any{"x", nil, int64(8)})
	query, params = r.insertSQL(input, array(sym("caption")))
	if !strings.Contains(query, "ON DUPLICATE KEY UPDATE `updated_at` = CASE WHEN NOT (`room` <=> ?) OR (`caption` <=> VALUES(`caption`)) THEN `updated_at` ELSE CURRENT_TIMESTAMP(6) END, `caption` = IF(") {
		t.Fatal(query)
	}
	equal(t, params, []any{"x", nil, int64(8), int64(8), int64(8), nil})
	const old = "2001-01-01 01:02:03"
	input.Put("updated_at", old)
	query, params = r.insertSQL(input, array(sym("caption"), sym("updated_at")))
	if strings.Contains(query, "CASE WHEN") || strings.Count(query, "CURRENT_TIMESTAMP(6)") != 1 {
		t.Fatal(query)
	}
	equal(t, params, []any{"x", nil, old, int64(8), int64(8), nil, int64(8), old})
}

func TestUpdateNeedsOneMatchingPrimaryKey(t *testing.T) {
	c := fixture(t)
	if _, err := c.v.db.Exec(`
		CREATE TABLE shelves (id INTEGER, slot INTEGER, note TEXT);
		CREATE TABLE books (id INTEGER, slot INTEGER, note TEXT, PRIMARY KEY (id,slot));
		CREATE TABLE pens (id INTEGER, slot INTEGER PRIMARY KEY, note TEXT);
		INSERT INTO shelves VALUES (1,2,'first'),(1,3,'second');
		INSERT INTO books SELECT * FROM shelves;
		INSERT INTO pens SELECT * FROM shelves;
	`); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"shelves", "books", "pens"} {
		c.v.model(table, table, "id")
		row := c.call(klass(table), "find", int64(1))
		expect(t, dbError, func() { c.call(row, "update!", hash("note", "changed")) })
		equal(t, c.call(c.call(klass(table), "order", "slot"), "pluck", "note"), array("first", "second"))
	}
}

func TestRecordProjectionsUseReaders(t *testing.T) {
	c := fixture(t)
	room := klass("Room")
	q := c.call(room, "where", hash("number", int64(4)))
	x := c.call(q, "first").(*object)
	x.attrs.Put("@cache", "internal")
	reads := 0
	c.v.readers = map[string]func(*object) any{
		"label":  func(row *object) any { reads++; return "public" },
		"lights": func(row *object) any { t.Fatal("dispatched an association"); return nil },
		"clear":  func(row *object) any { t.Fatal("dispatched a non-column method"); return nil },
	}
	equal(t, c.call(x, "[]", "label"), "arch")
	equal(t, jsonText(c.call(x, "slice", sym("lit"), sym("label"))), `{"lit":true,"label":"public"}`)
	opts := hash(sym("only"), array(sym("lit"), sym("label"), sym("label"), "@cache", "clear", "lights"))
	for _, collection := range []any{q, array(x)} {
		equal(t, jsonText(c.call(collection, "as_json", opts)), `[{"lit":true,"label":"public"}]`)
	}
	equal(t, jsonText(c.projectRecord(x, x.attrs.Keys, true)), `{"number":4,"label":"public","lit":true}`)
	equal(t, reads, 4)
	for _, key := range []string{"clear", "lights", "@cache"} {
		expect(t, dbError, func() { c.call(x, "slice", key) })
	}
	c.v.readers["label"] = func(*object) any { raise("RuntimeError"); return nil }
	expect(t, "RuntimeError", func() { c.call(x, "slice", "label") })
	expect(t, "RuntimeError", func() { c.call(q, "as_json", opts) })
}
