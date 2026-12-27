Rails.application.routes.draw do
  get "shelves/:shelf_id/books", to: "books#index"
  get "shelves/:shelf_id/books/:shade", to: "books#by_shade"
end
