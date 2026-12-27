json.tile do |json|
  json.partial! "tiles/tile", tile: @tile
end
json.selected true
json.note nil
