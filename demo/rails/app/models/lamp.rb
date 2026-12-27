class Lamp < ActiveRecord::Base
  scope :in_hall, ->(hall) { where(hall: hall).order(:id) }
end
