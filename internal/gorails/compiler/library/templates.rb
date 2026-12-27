class ShiftedProgram
  # Write each node separately, preserving the first error and any bytes
  # already written by a wrapper. Field names go through Go field lookup.
  def execute_text_template(template, writer, name, data)
    template.templates.fetch(name).each do |part|
      text = part.is_a?(Array) ? get(data, part.first) : part
      raise Unsupported unless text.is_a?(String)

      _, error = call(writer, "Write", text.b)
      return error if error
    end
    nil
  end
end
