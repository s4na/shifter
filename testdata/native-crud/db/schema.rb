ActiveRecord::Schema[8.1].define(version: 2026_01_01_000001) do
  create_table "stamps", force: :cascade do |t|
    t.string "shade", null: false
    t.integer "copies", default: 1, null: false
  end
end
