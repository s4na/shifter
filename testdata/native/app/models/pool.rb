class Pool < ActiveRecord::Base
  has_many :marks

  def self.shift(pool, amount)
    transaction do
      pool.update!(level: pool.level + amount)
      raise ActiveRecord::Rollback if pool.level < 0
    end
    pool.reload
  end
end
