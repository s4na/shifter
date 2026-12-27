class StampsController < ActionController::API
  before_action :find_stamp, only: [:show, :update, :destroy]

  rescue_from ActionController::ParameterMissing do
    render json: { error: "stamp required" }, status: :bad_request
  end

  rescue_from ActiveRecord::RecordNotFound do
    head :not_found
  end

  def create
    stamp = Stamp.create!(stamp_params)
    render json: stamp, status: :created
  end

  def show
    matching = Stamp.where(id: @stamp.id)
    render json: {
      item: @stamp,
      rows: matching,
      selection: @stamp.slice(:copies),
      page: { results: matching.to_a }
    }
  end

  def update
    @stamp.update!(stamp_params)
    render json: [@stamp].as_json(only: [:id, :shade, :copies])
  end

  def destroy
    @stamp.destroy!
    head :no_content
  end

  private

  def find_stamp
    @stamp = Stamp.find(params["id"].to_i)
  end

  def stamp_params
    params.require(:stamp).permit(:shade)
  end
end
