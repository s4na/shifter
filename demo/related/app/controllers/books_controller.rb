class BooksController < ActionController::API
  before_action :load_shelf, only: :by_shade

  def index
    shelf = Shelf.find_by(id: params[:shelf_id])
    if shelf
      render json: shelf.books.order(:id), only: [:id, :title]
    else
      render json: { error: "no shelf" }, status: :not_found
    end
  end

  def by_shade
    render json: @shelf.books.where(shade: params[:shade]).order(id: :desc).limit(1), except: :shelf_id
  end

  private

  def load_shelf
    @shelf = Shelf.find_by(id: params[:shelf_id])
    render json: { error: "no shelf" }, status: :not_found unless @shelf
  end
end
