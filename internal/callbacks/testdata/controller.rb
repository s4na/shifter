class ScoresController < ActionController::Base
  after_action :finish
  before_action :load_one
  around_action :measure
  before_action :authorize, if: :checking?
  after_action :clean

  def show
    $events << "show"
    head :no_content
  end

  private

  def finish = $events << "finish"
  def load_one = $events << "load"
  def clean = $events << "clean"
  def checking? = params[:role] != "guest"

  def authorize
    $events << "authorize"
    head :unauthorized if params[:role] == "denied"
  end

  def measure
    $events << "start"
    if params[:role] == "skip"
      head :forbidden
    else
      yield
    end
    $events << "stop"
  end
end
