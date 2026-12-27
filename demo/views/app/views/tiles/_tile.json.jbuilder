json.cache! tile do
  json.(tile, :id, :label)
  json.badge tile.badge&.name
  json.path tile_path(tile.id)
  json.visible active? ? tile.visible_to?(viewer) : false
  json.rank tile.rank || 100
end
