class ClocksController < BaseController
  class InvalidReading < StandardError; end

  CHECKS = false
  skip_before_action :check_badge, unless: -> { request.has_header?("HTTP_X_BADGE") }

  rescue_from InvalidReading do
    head :bad_request
  end

  def clock
    return head :forbidden unless params[:action] == "clock" && request.path_parameters[:controller] == "clocks"

    minute = request.query_parameters.fetch(:minute, "0")
    check_minute(minute)

    render json: { hour: minute.to_i / 60 }
  end

  private

  def check_minute(minute)
    raise InvalidReading.new unless minute.match?(/\A[0-9]+\z/)
  rescue InvalidReading
    raise
  end
end
