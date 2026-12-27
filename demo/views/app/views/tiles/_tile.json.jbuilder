json.cache! tile do
  json.(tile, :id, :label)
  json.badge tile.badge&.name
  json.path tile_path(tile.id)
  json.visible active? ? tile.visible_to?(viewer) : false
  json.code tile.id if local_assigns[:full] || !active?
  json.partial! "tiles/#{tile.style}/tag", tile: tile
  json.highlight(
    case tile.badge
    when Badge then true
    else false
    end
  )
  json.award do
    case tile.badge
    when Badge then json.label tile.badge.name
    end
  end
  json.rank tile.rank || 100
end
