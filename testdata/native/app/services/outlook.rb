require "net/http"

class Outlook
  CACHE = Redis.new(url: ENV.fetch("TIDE_CACHE"))
  SITE = URI(ENV.fetch("TIDE_SITE"))

  def reading
    note = CACHE.get("tide")

    return scale(note) if note

    answer = Net::HTTP.start(SITE.host, SITE.port) do |session|
      session.post(SITE.path, "north")
    end
    raise unless answer.is_a?(Net::HTTPSuccess)

    CACHE.setex("tide", 45, answer.body)
    scale(answer.body)
  end

  private

  def scale(note)
    values = JSON.parse(note)
    { levels: values.fetch("levels").map { |v| v * 2 } }
  end
end
