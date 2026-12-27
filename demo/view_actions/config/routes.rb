Rails.application.routes.draw do
  get "colors", to: "colors#index"
  get "sample", to: "colors#sample"
  get "empty", to: "colors#empty"
  get "card", to: "colors#card"
end
