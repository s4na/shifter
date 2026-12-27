Rails.application.routes.draw do
  resources :bulbs, only: [:index, :show, :create, :update, :destroy]
end
