# Handwritten controller for the generated Go-to-Rails routes and readers.
class PortedLampsController < ActionController::API
  def index
    rows = ShiftedQueries.fetch("list", params[:hall])
    render json: rows.map { |id, hall, watts| { id:, hall:, watts: } }
  end

  def show
    lamp = ShiftedRecords::LampsRow.find_by(id: params[:id])
    lamp ? render(json: lamp) : render(json: { error: "missing" }, status: 404)
  end
end

Rails.application.config.x.shifted_resolver = lambda do |route|
  action = { "api.list" => :index, "api.show" => :show }.fetch(route.fetch("target"))
  PortedLampsController.action(action)
end
