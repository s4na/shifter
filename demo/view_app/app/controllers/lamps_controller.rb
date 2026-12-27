class LampsController < ActionController::Base
  def index
    @lamps = Lamp.in_hall(params[:hall])
    render formats: [:json], layout: false
  end

  def show
    @lamp = Lamp.find_by(id: params[:id])
    if @lamp
      render formats: [:json], layout: false
    else
      render json: { error: "missing" }, status: :not_found
    end
  end
end
