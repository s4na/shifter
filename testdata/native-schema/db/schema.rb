ActiveRecord::Schema[8.1].define(version: 2026_01_01_000001) do
  create_table "bins", force: :cascade do |t|
    t.string "label", null: false
    t.index ["label"], name: "unique_label", unique: true
  end

  create_table "tags", force: :cascade do |t|
    t.integer "bin_id", null: false
    t.boolean "active", default: true, null: false
  end

  add_foreign_key "tags", "bins"
end
