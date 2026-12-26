Rails.application.routes.draw do
  get "/scale/:n", to: "numbers#calc_scale"
  get "/step/:n", to: "numbers#calc_step"
end
