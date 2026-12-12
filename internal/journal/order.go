package journal

// Less ставит более свежую запись первой. При равном времени первым идёт больший ID.
func Less(a, b Entry) bool {
	if order := a.At.Compare(b.At); order != 0 {
		return order > 0
	}
	return a.ID > b.ID
}
