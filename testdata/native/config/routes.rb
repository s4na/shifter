Rails.application.routes.draw do
  get "/ready", to: ->(env) { [200, { "content-type" => "text/plain; charset=utf-8" }, ["ready"]] }
  get "/clock", to: "clocks#clock"
  get "/tides/:id", to: "tides#show"
  patch "/tides/:id", to: "tides#adjust"
  get "/forecast", to: "tides#forecast"
end
