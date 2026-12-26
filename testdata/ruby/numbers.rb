def scale(n)
  3 * n + 6
end

def active(n)
  n > 4 && n <= 9
end

def price(n)
  if n >= 0
    n + n
  else
    return -n
  end
end
