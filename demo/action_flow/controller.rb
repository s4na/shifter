class ItemsController < ActionController::Base
  before_action :authorize, only: :show
  def show
    load_item(params[:id])
    if blocked?
      redirect_to journal_path, alert: "Blocked."
    elsif summary?
      render json: { id: params[:id] }, status: :accepted
    else
      render :show
    end
  rescue Missing
    redirect_to journal_path, notice: "Missing."
  end
  def index
    render json: flash.to_hash
  end

  private

  def authorize
    head :forbidden unless request.get_header("demo.member")
  end

  def load_item(id)
    raise Missing if id == "absent"
    @value = id
  end

  def blocked? = @value == "blocked"
  def summary? = @value == "summary"
end

class Missing < StandardError; end
