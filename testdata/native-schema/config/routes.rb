Rails.application.routes.draw do
  get "/bins", to: "bins#index"
  post "/bins", to: "bins#create"
end
