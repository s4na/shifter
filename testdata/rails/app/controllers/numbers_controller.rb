class NumbersController < ActionController::API
  before_action do
    raw = params[:n]
    unless request.path_parameters[:format].nil? && /\A[+-]?[0-9]+\z/.match?(raw) && raw.to_i.between?(-2147483648, 2147483647)
      render plain: "invalid number\n", status: 400
    end
  end

  def calc_scale
    n = params[:n].to_i
    render json: { value: 3 * n + 6 }
  end

  def calc_step
    n = params[:n].to_i
    render json: { active: n > 4 }
  end
end
