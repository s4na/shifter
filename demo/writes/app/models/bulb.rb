class Bulb < ActiveRecord::Base
  validates :label, presence: true
end
