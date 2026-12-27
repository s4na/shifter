Rails.application.routes.draw do
  resources :stamps, only: [:create, :show, :update, :destroy]
end
