ActiveRecord::Schema.define do
  create_table "bulbs" do |t|
    t.string "label", null: false
    t.integer "watts"
    t.boolean "lit"
    t.index ["label"], unique: true
  end
end
