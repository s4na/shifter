Rails.application.routes.draw do
  get "/halls/:hall/lamps", to: "lamps#index"
  resources :lamps, only: :show
end
