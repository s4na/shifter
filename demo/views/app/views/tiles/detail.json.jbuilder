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
json.preview @tiles.first(1), partial: "tiles/tile", as: :tile
json.caption tile_caption([@tile.id, *@tags], style: :brief, link: tile_path(@tile.id)).name
json.more tile_count > 1
