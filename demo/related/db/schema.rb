ActiveRecord::Schema.define do
  create_table "shelves" do |t|
    t.string "title", null: false
  end
  create_table "books" do |t|
    t.integer "shelf_id", null: false
    t.string "title"
    t.string "shade", null: false
  end
end
