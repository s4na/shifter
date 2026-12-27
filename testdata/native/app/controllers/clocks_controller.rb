class ClocksController < BaseController
  CHECKS = false
  skip_before_action :check_badge, unless: -> { request.has_header?("HTTP_X_BADGE") }

  def clock
    return head :forbidden unless params[:action] == "clock" && request.path_parameters[:controller] == "clocks"

    minute = request.query_parameters.fetch(:minute, "0")
    return head :bad_request unless minute.match?(/\A[0-9]+\z/)

    render json: { hour: minute.to_i / 60 }
  end
end
