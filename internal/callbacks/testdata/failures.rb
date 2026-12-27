class MeterFailure < StandardError; end
module Sensor
  class Timeout < StandardError; end
end
class SiteController < ActionController::API
  before_action :check_badge
  after_action :audit
  rescue_from MeterFailure, Sensor::Timeout do
    render json: { message: "try again" }, status: 503
  end

  def check_badge
    $events << "badge"
    case request.get_header("HTTP_X_BADGE")
    when "" then head :unauthorized
    when "invalid" then raise MeterFailure
    end
  end

  def audit
    $events << "audit"
    raise MeterFailure if request.get_header("HTTP_X_BADGE") == "late"
  end
end

class MetersController < SiteController
  skip_before_action :check_badge, unless: -> { request.has_header?("HTTP_X_BADGE") }
  def show
    $events << "action"
    raise Sensor::Timeout if request.get_header("HTTP_X_BADGE") == "delay"
    head :no_content
  end
end
