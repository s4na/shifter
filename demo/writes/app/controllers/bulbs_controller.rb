class BulbsController < ActionController::API
  def index
    render json: Bulb.order(:id)
  end

  def show
    bulb = Bulb.find_by(id: params[:id])
    bulb ? render(json: bulb) : render(json: { error: "missing" }, status: 404)
  end

  def create
    bulb = Bulb.create!(bulb_params)
    render json: bulb, status: :created
  end

  def update
    bulb = Bulb.find(params[:id])
    bulb.update!(params.expect(bulb: [:label, :watts, :lit]))
    render json: bulb
  end

  def destroy
    bulb = Bulb.find(params[:id])
    bulb.destroy!
    head :no_content
  end

  private

  def bulb_params
    params.require(:bulb).permit(:label, :watts, :lit)
  end
end
