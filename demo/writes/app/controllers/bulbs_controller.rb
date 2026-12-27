class BulbsController < ActionController::API
  before_action :load_visible, only: :show
  before_action :load_for_update, only: %i[update destroy]

  def index
    render json: Bulb.order(:id)
  end

  def show
    render json: @bulb
  end

  def create
    bulb = Bulb.new(bulb_params)
    if bulb.save
      render json: bulb, status: :created
    else
      render json: bulb.errors, status: :unprocessable_content
    end
  end

  def update
    if @bulb.update(params.expect(bulb: [:label, :watts, :lit]))
      render json: @bulb
    else
      render json: @bulb.errors, status: :unprocessable_content
    end
  end

  def destroy
    @bulb.destroy!
    head :no_content
  end

  private

  def load_visible
    @bulb = Bulb.find_by(id: params[:id])
    render json: { error: "missing" }, status: :not_found unless @bulb
  end

  def load_for_update
    @bulb = Bulb.find(params[:id])
  end

  def bulb_params
    params.require(:bulb).permit(:label, :watts, :lit)
  end
end
