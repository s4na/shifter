json.cards @tiles, partial: "tiles/tile", as: :tile
json.labels @tiles do |tile|
  json.extract! tile, :id
  json.caption tile.label
end
json.info do
  json.version 1
  json.title "Room"
end
