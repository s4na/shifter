json.partial! "tiles/tile", tile: @tile
json.selected true
if active? && @tile.label
  json.note "Open"
else
  json.note nil
end
json.extra @tile.id unless active?
json.optional do
  json.id @tile.id if active?
end
json.selected_tiles @tiles do |tile|
  json.id tile.id if tile.badge
end
