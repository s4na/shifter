# frozen_string_literal: true

require "rails"
require "action_controller/railtie"
require_relative "../lib/program"

module ShiftedAPI
  class Application < Rails::Application
    config.root = File.expand_path("..", __dir__)
    config.load_defaults 8.1
    config.api_only = true
    config.eager_load = false
    config.secret_key_base = SecureRandom.hex(64)
    config.logger = Logger.new(File::NULL)
    config.action_dispatch.show_exceptions = :none
    config.x.shifted_resolver = lambda do |route|
      ->(env) { ShiftedProgram.new.serve(route, env) }
    end
    config.middleware.delete Rack::MethodOverride
  end
end
