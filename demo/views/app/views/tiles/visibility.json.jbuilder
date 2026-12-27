json.tagged !!@tile.badge
json.label @tile.label if local_assigns[:full] || !active?
json.code @tile.id unless !active? || !(@tile.label && @tile.badge)
json.cards @tiles, partial: "tiles/tile", as: :tile
