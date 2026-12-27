class ColorsController < ActionController::Base
  before_action :require_reader

  def index
    @tones = available_tones
  end

  def sample
    @tones = ["gold"]
    render :index, status: :accepted
  end

  def empty
  end

  def card
    respond_to do |format|
      format.json
      format.html { head :no_content }
    end
  end

  private

  def available_tones
    params[:empty] ? [] : %w[red blue]
  end

  def require_reader
    head :forbidden unless params[:role] == "reader"
  end
end
