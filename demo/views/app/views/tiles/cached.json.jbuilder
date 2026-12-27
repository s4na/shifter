json.array! @tiles, partial: "tiles/tile", as: :tile, cached: ->(tile) { [tile, tile.rank] }
