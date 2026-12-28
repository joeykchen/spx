package runtime

// Forever calls body and yields at every loop edge.
// The yield function belongs to the embedding scheduler.
func Forever(body, yield func()) {
	if body == nil || yield == nil {
		return
	}
	for {
		body()
		yield()
	}
}

// Repeat calls body count times and yields after each call.
func Repeat(count int, body, yield func()) {
	if body == nil || yield == nil {
		return
	}
	for range count {
		body()
		yield()
	}
}

// RepeatUntil calls body until condition becomes true.
func RepeatUntil(condition func() bool, body, yield func()) {
	if condition == nil || body == nil || yield == nil {
		return
	}
	for !condition() {
		body()
		yield()
	}
}

// WaitUntil yields until condition becomes true.
func WaitUntil(condition func() bool, yield func()) {
	if condition == nil || yield == nil {
		return
	}
	for !condition() {
		yield()
	}
}
