package main

import (
	"strings"
	"testing"
)

func lifecycleFixture(t *testing.T) (*frame, klass) {
	t.Helper()
	c := fixture(t)
	_, err := c.v.db.Exec(`
	CREATE TABLE batches (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		code TEXT UNIQUE ON CONFLICT REPLACE,
		size INTEGER NOT NULL DEFAULT 6,
		created_at DATETIME(6) NOT NULL, updated_at DATETIME(6) NOT NULL
	);
	CREATE TRIGGER expire AFTER INSERT ON batches WHEN NEW.code = 'expire'
	BEGIN DELETE FROM batches WHERE id = NEW.id; END;
	CREATE TABLE weights (id INTEGER PRIMARY KEY, mass REAL NOT NULL DEFAULT 1.5);
	CREATE TABLE defaults (id INTEGER PRIMARY KEY, cost INTEGER NOT NULL DEFAULT 10);`)
	if err != nil {
		t.Fatal(err)
	}
	c.v.model("Batch", "batches", "id")
	c.v.model("Weight", "weights", "id")
	c.v.model("Default", "defaults", "id")
	return c, klass("Batch")
}

func TestStrictCreate(t *testing.T) {
	c, m := lifecycleFixture(t)
	x := c.call(m, "create!", hash(sym("code"), "red", "created_at", nil))
	equal(t, c.call(x, "id"), int64(1))
	equal(t, c.call(x, "size"), int64(6))
	created := c.call(x, "created_at").(string)
	equal(t, c.call(x, "updated_at"), created)
	c.call(x, "update!", hash("size", int64(7)))
	expect(t, dbError, func() { c.call(m, "create!", hash("code", "red")) })
	equal(t, c.call(c.call(x, "reload"), "size"), int64(7))
	const past = "2000-01-01 12:00:00"
	y := c.call(m, "create!", hash("id", int64(50), "code", "blue", "created_at", past))
	equal(t, c.call(y, "id"), int64(50))
	equal(t, c.call(y, "created_at"), past)
	equal(t, c.call(m, "count"), int64(2))
	z := c.call(klass("Default"), "create!", hash())
	equal(t, c.call(z, "cost"), int64(10))
	custom := c.call(klass("Room"), "create!", hash("label", "hall"))
	equal(t, c.call(custom, "id"), int64(10))
	for _, bad := range []*dict{hash("id", "50"), hash("unknown", "x"), hash("code", "x", sym("code"), "x")} {
		expect(t, dbError, func() { c.call(m, "create!", bad) })
	}
	if _, ok := c.record(c.call(m, "where", hash("code", "red")), "create!", []any{hash()}, nil); ok {
		t.Fatal("accepted a scoped create")
	}
}

func TestCreateRollsBackOnReadFailure(t *testing.T) {
	c, m := lifecycleFixture(t)
	weight := klass("Weight")
	// The insert succeeds, but its REAL default is not a supported scalar.
	// A failed reload must leave no row, even with a surrounding rescue.
	expect(t, dbError, func() { c.call(weight, "create!", hash()) })
	equal(t, c.call(weight, "count"), int64(0))
	expect(t, "ActiveRecord::RecordNotFound", func() { c.call(m, "create!", hash("code", "expire")) })
	c.record(m, "transaction", nil, func(...any) any {
		c.call(m, "create!", hash("code", "keep"))
		expect(t, dbError, func() { c.call(weight, "create!", hash()) })
		return nil
	})
	equal(t, c.call(weight, "count"), int64(0))
	equal(t, c.call(m, "count"), int64(1))
	var abandoned *object
	c.record(m, "transaction", nil, func(...any) any {
		abandoned = c.call(m, "create!", hash("id", int64(90))).(*object)
		raise("ActiveRecord::Rollback")
		return nil
	})
	equal(t, abandoned.persisted, false)
	equal(t, c.call(m, "count"), int64(1))
}

func TestCreateRequiresIntegerPrimaryKey(t *testing.T) {
	c, m := lifecycleFixture(t)
	_, err := c.v.db.Exec(`
		CREATE TABLE singles (id TEXT PRIMARY KEY);
		CREATE TABLE samples (id INTEGER);
		CREATE TABLE sets (id INTEGER, other INTEGER, PRIMARY KEY(id,other));
		CREATE TABLE units (id INTEGER, other INTEGER PRIMARY KEY);`)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"singles", "samples", "sets", "units"} {
		c.v.model(table, table, "id")
		expect(t, dbError, func() { c.call(klass(table), "create!", hash("id", int64(1))) })
		equal(t, c.call(klass(table), "count"), int64(0))
	}
	model := c.v.models[string(m)]
	c.v.ormColumns(model)
	c.v.dialect = "mysql"
	r := &relation{v: c.v, model: model}
	query, args, id := r.createSQL(hash("code", "bound"), r.integerKey())
	equal(t, id, nil)
	equal(t, len(args), 3)
	if strings.Contains(query, "bound") || query != "INSERT INTO `batches` (`code`, `created_at`, `updated_at`) VALUES (?, ?, ?)" {
		t.Fatal(query)
	}
}

func TestDestroyTargetsOriginalKey(t *testing.T) {
	c, m := lifecycleFixture(t)
	a := c.call(m, "create!", hash("code", "red")).(*object)
	b := c.call(m, "create!", hash("code", "blue"))
	a.attrs.Put("id", c.call(b, "id"))
	expect(t, dbError, func() { c.call(a, "destroy!") })
	expect(t, dbError, func() { c.call(a, "update!", hash("size", int64(8))) })
	equal(t, c.call(m, "count"), int64(2))
	equal(t, c.call(c.call(b, "reload"), "size"), int64(6))
	a.attrs.Put("id", a.originalID)
	if c.call(a, "destroy!") != a {
		t.Fatal("lost destroyed instance")
	}
	equal(t, c.call(a, "code"), "red")
	equal(t, c.call(m, "pluck", "code"), array("blue"))
	equal(t, a.persisted, false)
	equal(t, a.attrs.frozen, true)
	c.call(m, "create!", hash("id", a.originalID, "code", "replacement"))
	expect(t, dbError, func() { c.call(a, "destroy!") })
	expect(t, dbError, func() { c.call(a, "update!", hash("size", int64(42))) })
	equal(t, c.call(c.call(m, "find", a.originalID), "size"), int64(6))
}

func TestDestroyRollbackAndRefusals(t *testing.T) {
	c, m := lifecycleFixture(t)
	x := c.call(m, "create!", hash("code", "leaf")).(*object)
	c.record(m, "transaction", nil, func(...any) any {
		c.call(x, "destroy!")
		equal(t, c.call(m, "count"), int64(0))
		raise("ActiveRecord::Rollback")
		return nil
	})
	equal(t, x.persisted, true)
	equal(t, x.attrs.frozen, false)
	c.call(x, "update!", hash("size", int64(3)))
	equal(t, c.call(c.call(x, "reload"), "size"), int64(3))
	// A foreign key failure does not mark the parent as destroyed.
	room := c.call(klass("Room"), "find", int64(4)).(*object)
	expect(t, dbError, func() { c.call(room, "destroy!") })
	equal(t, room.persisted, true)
	equal(t, c.call(room, "id"), int64(4))
	tag := c.call(klass("Tag"), "find_by", hash("code", "x"))
	expect(t, dbError, func() { c.call(tag, "destroy!") })
	equal(t, c.call(klass("Tag"), "count"), int64(1))
	c.call(c.call(m, "where", hash("code", "leaf")), "delete_all")
	expect(t, dbError, func() { c.call(x, "destroy!") })
}

func TestEmptyUpdateLeavesTimestampsIntact(t *testing.T) {
	c, m := lifecycleFixture(t)
	const past = "2000-01-01 12:00:00"
	x := c.call(m, "create!", hash("code", "fixed", "updated_at", past))
	equal(t, c.call(x, "update!", hash()), true)
	equal(t, c.call(c.call(x, "reload"), "updated_at"), past)
	equal(t, c.call(x, "code"), "fixed")
}

func TestRollbackKeepsChangesForRetry(t *testing.T) {
	for _, tc := range []struct {
		name  string
		retry *dict
		size  int64
		code  any
	}{
		{"same value", hash("size", int64(9)), 9, nil},
		{"another field", hash("code", "green"), 9, "green"},
		{"empty", hash(), 9, nil},
		{"revert one field", hash("size", int64(6)), 6, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, m := lifecycleFixture(t)
			const past = "2000-01-01 12:00:00"
			x := c.call(m, "create!", hash("code", "red", "updated_at", past))
			id := c.call(x, "id")
			c.record(m, "transaction", nil, func(...any) any {
				c.call(x, "update!", hash("size", int64(8)))
				c.call(x, "update!", hash("size", int64(9), "code", nil))
				raise("ActiveRecord::Rollback")
				return nil
			})
			equal(t, c.call(x, "size"), int64(9))
			equal(t, c.call(x, "code"), nil)
			stamp := c.call(x, "updated_at")
			stored := c.call(m, "find", id)
			equal(t, c.call(stored, "size"), int64(6))
			equal(t, c.call(stored, "code"), "red")
			equal(t, c.call(stored, "updated_at"), past)
			c.call(x, "update!", tc.retry)
			stored = c.call(m, "find", id)
			equal(t, c.call(stored, "size"), tc.size)
			equal(t, c.call(stored, "code"), tc.code)
			equal(t, c.call(stored, "updated_at"), stamp)
		})
	}
}

func TestReloadAndSuccessfulRetryClearDirtyFields(t *testing.T) {
	c, m := lifecycleFixture(t)
	x := c.call(m, "create!", hash("code", nil))
	id := c.call(x, "id")
	rollback := func(code string) {
		c.record(m, "transaction", nil, func(...any) any {
			c.call(x, "update!", hash("code", code))
			raise("ActiveRecord::Rollback")
			return nil
		})
	}
	rollback("pending")
	other := c.call(m, "find", id)
	c.call(other, "update!", hash("size", int64(12)))
	c.record(m, "transaction", nil, func(...any) any {
		c.call(x, "update!", hash())
		return nil
	})
	c.call(other, "reload")
	equal(t, c.call(other, "size"), int64(12))
	equal(t, c.call(other, "code"), "pending")
	c.call(other, "update!", hash("code", "stored"))
	c.call(x, "update!", hash())
	equal(t, c.call(c.call(m, "find", id), "code"), "stored")
	rollback("discard")
	c.call(x, "reload")
	equal(t, c.call(x, "code"), "stored")
	c.call(other, "update!", hash("code", "latest"))
	c.call(x, "update!", hash("size", int64(14)))
	equal(t, c.call(c.call(m, "find", id), "code"), "latest")
}

func TestFailedUpdateRetainsOtherAssignments(t *testing.T) {
	c := fixture(t)
	m := klass("Light")
	x := c.call(m, "find", int64(11))
	expect(t, dbError, func() { c.call(x, "update!", hash("position", int64(9), "lux", int64(-1))) })
	equal(t, c.call(x, "lux"), int64(-1))
	equal(t, c.call(x, "position"), int64(9))
	equal(t, c.call(c.call(m, "find", int64(11)), "position"), int64(1))
	c.call(x, "update!", hash("lux", int64(72)))
	equal(t, c.call(c.call(m, "find", int64(11)), "position"), int64(9))
}

func jsonFixture(t *testing.T) (*frame, klass) {
	t.Helper()
	c := fixture(t)
	if _, err := c.v.db.Exec(`CREATE TABLE packets (
		id INTEGER PRIMARY KEY, content json, tags JSON, label TEXT, updated_at DATETIME
	)`); err != nil {
		t.Fatal(err)
	}
	c.v.model("Packet", "packets", "id")
	return c, klass("Packet")
}

func TestJSONBindings(t *testing.T) {
	c, m := jsonFixture(t)
	id := int64(7)
	stored := func(want any) {
		t.Helper()
		var value any
		if err := c.v.db.QueryRow("SELECT content FROM packets WHERE id = 7").Scan(&value); err != nil {
			t.Fatal(err)
		}
		equal(t, value, want)
	}
	c.call(m, "insert", hash("id", id, "content", "[1]", "label", "[1]"))
	stored(`"[1]"`)
	opts := hash(sym("update_only"), array(sym("content")))
	c.call(m, "upsert", hash("id", id, "content", array(nil, true, 1.0)), opts)
	stored(`[null,true,1.0]`)
	equal(t, c.call(m, "pluck", "content", "label"), array(array(array(nil, true, 1.0), "[1]")))
	x := c.call(m, "find", id)
	for _, tc := range []struct{ value, raw any }{
		{nil, nil}, {false, "false"}, {true, "true"}, {"null", `"null"`}, {"123", `"123"`},
		{int64(9007199254740993), int64(9007199254740993)}, {0.125, 0.125},
		{hash("n", array(nil, false, 2.5)), `{"n":[null,false,2.5]}`},
	} {
		c.call(x, "update!", hash("content", tc.value))
		equal(t, c.call(x, "content"), tc.value)
		stored(tc.raw)
		equal(t, c.call(c.call(x, "reload"), "content"), tc.value)
	}
}

func TestMutableJSONChanges(t *testing.T) {
	c, m := jsonFixture(t)
	const past = "2000-01-01 12:00:00"
	x := c.call(m, "create!", hash("content", hash(sym("x"), true, sym("y"), 1.25), "tags", array(), "updated_at", past))
	c.call(x, "update!", hash("content", hash("y", 1.25, "x", true)))
	equal(t, c.call(c.call(x, "reload"), "updated_at"), past)
	c.record(m, "transaction", nil, func(...any) any {
		c.call(x, "content").(*dict).Put("x", false)
		c.call(x, "update!", hash())
		equal(t, c.call(m, "pluck", "content"), array(hash("x", false, "y", 1.25)))
		raise("ActiveRecord::Rollback")
		return nil
	})
	equal(t, c.call(m, "pluck", "content"), array(hash("x", true, "y", 1.25)))
	tags := c.call(x, "tags").(*list)
	*tags = append(*tags, sym("ready"))
	c.call(x, "update!", hash())
	*tags = append(*tags, "stale")
	equal(t, c.call(x, "tags"), array("ready"))
	equal(t, c.call(m, "pluck", "content", "tags"), array(array(hash("x", false, "y", 1.25), array("ready"))))
}

func TestRefusedJSONOperations(t *testing.T) {
	c, m := jsonFixture(t)
	x := c.call(m, "create!", hash("content", true))
	c.v.association("Packet", "room", "belongs_to", "Room", "content", "")
	for _, f := range []func(){
		func() { c.call(m, "insert", hash("content", 1.0)) },
		func() { c.call(x, "update!", hash("label", array())) },
		func() { c.call(x, "update!", hash("content", -2.0)) },
		func() { c.call(c.call(m, "where", hash("CONTENT", "true")), "delete_all") },
		func() { c.call(c.call(m, "group", "content"), "count") },
		func() { c.call(c.call(m, "order", "content"), "first") },
		func() { c.call(c.call(m, "joins", "room"), "count") },
	} {
		expect(t, dbError, f)
	}
	expect(t, "JSON::GeneratorError", func() {
		c.call(m, "insert", hash("content", hash("x", true, sym("x"), false)))
	})
	equal(t, c.call(m, "pluck", "content"), array(true))
	if _, err := c.v.db.Exec(`UPDATE packets SET content = '{"x":1,"x":2}'`); err != nil {
		t.Fatal(err)
	}
	expect(t, "JSON::ParserError", func() { c.call(x, "reload") })
}
