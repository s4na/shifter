package sqllinks_test

import (
	"strings"
	"testing"
)

const listing = `package inventory
import("context"; "database/sql")
type Item struct{ ID int64; Title string; Weight int64 }
type Store struct{ db *sql.DB }
func (s *Store) Find(ctx context.Context,id int64)(Item,error){
 return decode(s.db.QueryRowContext(ctx,"SELECT id,title,weight FROM goods WHERE id = ?",id))
}
func decode(row *sql.Row)(Item,error) {
 var value Item
 err:=row.Scan(&value.ID,&value.Title,weight{&value.Weight})
 return value,err
}`
const itemPage = `package web
import("net/http";"fmt";data "example.invalid/desk/inventory")
type server struct{ db *data.Store }
func (s server) register(m *http.ServeMux){m.HandleFunc("GET /product",s.page)}
func (s server) page(w http.ResponseWriter,r *http.Request){
 item,err:=s.db.Find(r.Context(),7)
 if err!=nil{http.NotFound(w,r);return}
 if item.ID==0{item:=other(); fmt.Fprint(w,item.Title);return}
 report(item)
 fmt.Fprint(w,item.Title,item.Weight)
}`

func TestReferencesTrackOnlyTheLocalReturnedByTheQuery(t *testing.T) {
	p := inspect(t, itemPage, listing)
	if len(p.links.Links) != 1 || len(p.links.Reads) != 0 {
		t.Fatal(p.links)
	}
	row := p.links.Links[0].Row
	if row == nil || row.Target != "item" || len(row.Uses) != 4 || row.CustomReceiver {
		t.Fatal(row)
	}
	for i, want := range []int{1, 0, 2, 0} {
		if u := row.Uses[i]; u.Column != want || u.Hook == "" {
			t.Fatal(row)
		}
	}
	if row.Uses[3].Member != "Weight" || row.Uses[1].Member != "" {
		t.Fatal(row)
	}
	for _, change := range []string{"item=other()", "item.Title=other()", "item.ID += 1", "report(&item)"} {
		web := strings.Replace(itemPage, "report(item)", change, 1)
		if p := inspect(t, web, listing); len(p.links.Links) != 1 || p.links.Links[0].Row != nil {
			t.Fatal(change, p.links)
		}
	}
}
