require "rails"
require "action_controller/railtie"

class NumbersApp < Rails::Application
  config.load_defaults 8.0
  config.root = File.expand_path("..", __dir__)
  config.api_only = true
  config.eager_load = false
  config.logger = Logger.new(nil)
  config.secret_key_base = SecureRandom.hex(64)
end

Rails.application.initialize!
