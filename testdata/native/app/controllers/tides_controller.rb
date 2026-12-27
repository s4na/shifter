class TidesController < BaseController
  before_action :find_pool, only: [:show, :adjust]

  def show
    render json: { label: @pool.label, level: @pool.level, samples: @pool.marks.order(:id).pluck(:cm) }
  end

  def adjust
    n = offset
    return head :bad_request unless n.is_a?(Integer)

    Pool.shift(@pool, n)
    show
  end

  def forecast
    response.set_header("X-Region", "north")
    render json: Outlook.new.reading
  end

  private

  def find_pool
    @pool = Pool.find(request.path_parameters[:id].to_i)
  end

  def offset
    JSON.parse(request.body.read).fetch("offset")
  rescue JSON::ParserError, KeyError
    nil
  end
end
