class BinsController < ActionController::API
  def index
    render json: { names: Bin.order(:id).pluck(:label) }
  end

  def create
    text = request.body.read(100)
    return head :bad_request if text.blank?

    Bin.insert({ label: text })
    index
  end
end
