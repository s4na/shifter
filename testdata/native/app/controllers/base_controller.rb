class BaseController < ActionController::API
  CHECKS = true
  before_action :check_badge, if: -> { CHECKS }

  rescue_from ActiveRecord::RecordNotFound do
    head :not_found
  end

  private

  def check_badge
    head :forbidden unless request.get_header("HTTP_X_BADGE") == "blue"
  end
end
