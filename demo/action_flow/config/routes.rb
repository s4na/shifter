Rails.application.routes.draw do
  get "/items", to: "items#index", as: :journal
  get "/items/:id", to: "items#show"
end
