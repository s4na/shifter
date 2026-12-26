package main

func scale(n int) int { return (n + 2) * 3 }

func active(n int) bool { return n >= 5 && n < 10 }

func price(n int) int {
	if n < 0 {
		return -n
	} else {
		return n * 2
	}
}
