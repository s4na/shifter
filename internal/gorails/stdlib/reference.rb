# frozen_string_literal: true

class ShiftedProgram
  # Validate the name, tag and optional digest accepted by distribution/reference
  # v0.6.0. Only the normalized repository path counts toward the length limit.
  def valid_reference?(text)
    return false unless text.ascii_only?
    return false if text.match?(/\A[a-f0-9]{64}\z/)

    name, at, digest = text.partition("@")
    return false unless at.empty? || valid_reference_digest?(digest)

    registry, slash, rest = name.partition("/")
    hub = true
    if !slash.empty? && (registry == "localhost" || registry.match?(/[.:A-Z]/)) && valid_registry?(registry)
      name = rest
      hub = %w[docker.io index.docker.io].include?(registry)
    end
    path, colon, tag = name.partition(":")
    return false unless colon.empty? || tag.match?(/\A\w[\w.-]{0,127}\z/)

    path = "library/#{path}" if hub && !path.include?("/")
    path.bytesize <= 255 && path.match?(%r{\A[a-z0-9]+(?:(?:[./]|__?|-+)[a-z0-9]+)*\z})
  end

  def valid_registry?(registry)
    return registry.match?(/\A\[[a-fA-F0-9:]+\](?::\d+)?\z/) if registry.start_with?("[")
    host, colon, port = registry.partition(":")
    return false unless colon.empty? || port.match?(/\A\d+\z/)
    host.match?(/\A[a-zA-Z0-9.-]+\z/) && !".#{host}.".match?(/\.\.|\.-|-\./)
  end

  def valid_reference_digest?(digest)
    algorithm, _, hex = digest.partition(":")
    size = { "sha256" => 64, "sha384" => 96, "sha512" => 128 }[algorithm]
    hex.bytesize == size && hex.match?(/\A[a-f0-9]+\z/)
  end
end
