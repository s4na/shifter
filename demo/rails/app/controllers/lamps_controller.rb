class LampsController < ActionController::API
  def index
    render json: Lamp.in_hall(params[:hall])
  end

  def show
    lamp = Lamp.find_by(id: params[:id])
    lamp ? render(json: lamp) : render(json: { error: "missing" }, status: 404)
  end
end
