ActiveRecord::Schema.define do
  create_table "lamps" do |t|
    t.string "hall", null: false
    t.integer "watts"
  end
end
